package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strconv"
	"time"

	"github.com/apache/pulsar-client-go/pulsar"
	"my-clan-wars/config"
	"my-clan-wars/internal/fault"
	"my-clan-wars/services"
)

type retryDelay struct{}

func (retryDelay) Next(n uint32) time.Duration { return 2 * time.Second << min(n, 4) }

func options(cfg config.Config) (pulsar.ConsumerOptions, pulsar.ProducerOptions) {
	return pulsar.ConsumerOptions{
		Topic: cfg.PulsarTopic, SubscriptionName: cfg.PulsarSubscription, Type: pulsar.KeyShared,
		SubscriptionInitialPosition: pulsar.SubscriptionPositionEarliest,
		ReceiverQueueSize:           cfg.WorkerDefaults().Prefetch, NackBackoffPolicy: retryDelay{},
	}, pulsar.ProducerOptions{Topic: cfg.PulsarTopic, DisableBatching: true, SendTimeout: 6 * time.Second}
}

// Only the canonical positive decimal string IDs are accepted. Detect
// duplicate JSON fields before unmarshalling can overwrite an earlier ID.
func decodeWake(key string, body []byte) (services.Wake, error) {
	var w services.Wake
	if len(body) > 512 {
		return w, services.ErrInvalid
	}
	d := json.NewDecoder(bytes.NewReader(body))
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		return w, services.ErrInvalid
	}
	for d.More() {
		field, err := d.Token()
		if err != nil {
			return w, services.ErrInvalid
		}
		var id *int64
		switch field {
		case "world_id":
			id = &w.World
		case "city_id":
			id = &w.City
		case "event_id":
			id = &w.Event
		default:
			return w, services.ErrInvalid
		}
		var s string
		if *id != 0 || d.Decode(&s) != nil {
			return w, services.ErrInvalid
		}
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil || n <= 0 || strconv.FormatInt(n, 10) != s {
			return w, services.ErrInvalid
		}
		*id = n
	}
	if tok, err := d.Token(); err != nil || tok != json.Delim('}') || d.Decode(new(any)) != io.EOF ||
		w.World == 0 || w.City == 0 || w.Event == 0 || key != w.Key() {
		return w, services.ErrInvalid
	}
	return w, nil
}

func deliver(ctx context.Context, game *services.GameService, consumer pulsar.Consumer, msg pulsar.Message, afterAck func(services.Wake)) error {
	if game.Observer != nil {
		game.Observer.Count("received")
		if msg.RedeliveryCount() > 0 {
			game.Observer.Count("redelivered")
		}
	}
	w, err := decodeWake(msg.Key(), msg.Payload())
	if err == nil {
		if fault.TraceEnabled() {
			fault.TraceDelivery("received", msg.ID().String(), msg.Key(), w.Event, msg.RedeliveryCount())
		}
		err = game.HandleWake(ctx, w)
	}
	if errors.Is(err, services.ErrInvalid) {
		slog.Warn("invalid city wake", "message_id", msg.ID())
		if game.Observer != nil {
			game.Observer.Count("invalid_wake")
		}
	} else if err != nil {
		if game.Observer != nil {
			game.Observer.Count("nack")
			switch {
			case errors.Is(err, services.ErrUnavailable):
				game.Observer.Count("wake_paused")
			case errors.Is(err, services.ErrEarly):
				game.Observer.Count("wake_early")
			case errors.Is(err, services.ErrBlocked):
				game.Observer.Count("wake_blocked")
			case errors.Is(err, services.ErrBacklog):
				game.Observer.Count("wake_backlog")
			case services.Transient(err):
				game.Observer.Count("wake_transient")
			default:
				game.Observer.Count("wake_failed")
			}
		}
		consumer.Nack(msg)
		return err
	}
	valid := err == nil
	err = consumer.Ack(msg)
	if err == nil && fault.TraceEnabled() {
		fault.TraceDelivery("acked", msg.ID().String(), msg.Key(), w.Event, msg.RedeliveryCount())
	}
	if err == nil && game.Observer != nil {
		game.Observer.Count("ack")
	}
	if valid && err == nil && afterAck != nil {
		afterAck(w)
	}
	return err
}
