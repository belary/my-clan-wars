package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type backlogBroker struct {
	Instance, Host, Topic, Subscription, Directory, MetadataDirectory, MetadataURL, Config string
	ProcessID, Port, AdminPort                                                             int
}

type backlogStats struct {
	UTC                       time.Time
	Backlog, Unacked, Delayed int64
	Consumers                 int
	Type                      string
	Durable                   bool
	RedeliveryRatePerSecond   float64
}

func backlogGet(b backlogBroker) (backlogStats, error) {
	client := &http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	response, e := client.Get(fmt.Sprintf("http://%s:18080/admin/v2/persistent/%s/stats", b.Host, strings.TrimPrefix(b.Topic, "persistent://")))
	if e != nil {
		return backlogStats{}, e
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		return backlogStats{}, fmt.Errorf("owned topic unavailable; never recreate it")
	}
	var raw struct {
		Subscriptions map[string]struct {
			MsgBacklog, UnackedMessages, MsgDelayed int64
			Consumers                               []json.RawMessage
			Type                                    string
			IsDurable                               bool
			MsgRateRedeliver                        float64
		}
	}
	if e = json.NewDecoder(io.LimitReader(response.Body, 2<<20)).Decode(&raw); e != nil {
		return backlogStats{}, e
	}
	s, exists := raw.Subscriptions[b.Subscription]
	if !exists || !s.IsDurable || (s.Type != "Key_Shared" && !(len(s.Consumers) == 0 && s.Type == "None")) {
		return backlogStats{}, fmt.Errorf("owned durable Key_Shared subscription missing or changed; do not initialize")
	}
	return backlogStats{time.Now().UTC(), s.MsgBacklog, s.UnackedMessages, s.MsgDelayed, len(s.Consumers), s.Type, s.IsDurable, s.MsgRateRedeliver}, nil
}

func backlogWait(b backlogBroker, condition func(backlogStats) bool, timeout time.Duration) (backlogStats, error) {
	deadline := time.Now().Add(timeout)
	var last backlogStats
	for time.Now().Before(deadline) {
		s, e := backlogGet(b)
		if e == nil {
			last = s
			if condition(s) {
				return s, nil
			}
		}
		time.Sleep(300 * time.Millisecond)
	}
	return last, fmt.Errorf("owned subscription observation timeout")
}

func backlogHost(action, directory string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "pwsh", "-NoProfile", "-File", "scripts/d6-backlog-host.ps1", "-Action", action, "-Evidence", directory)
	file, e := os.OpenFile(filepath.Join(directory, "host-actions.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	defer file.Close()
	cmd.Stdout, cmd.Stderr = file, file
	if e = cmd.Run(); e != nil {
		return fmt.Errorf("owned backlog host action %s failed; inspect host-actions.log", action)
	}
	return nil
}

func backlogIdentity(b backlogBroker) (map[string]any, error) {
	identity := map[string]any{"instance": b.Instance, "topic": b.Topic, "subscription": b.Subscription, "broker_directory": b.Directory, "metadata_directory": b.MetadataDirectory, "metadata_url": b.MetadataURL}
	for name, path := range map[string]string{"broker_config_sha256": b.Config, "metadata_config_sha256": filepath.Join(b.MetadataDirectory, "zoo.cfg")} {
		data, e := os.ReadFile(path)
		if e != nil {
			return nil, e
		}
		identity[name] = fmt.Sprintf("%x", sha256.Sum256(data))
	}
	cookies := map[string]string{}
	e := filepath.WalkDir(b.Directory, func(path string, item os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !item.IsDir() && item.Name() == "VERSION" {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			relative, err := filepath.Rel(b.Directory, path)
			if err != nil {
				return err
			}
			cookies[filepath.ToSlash(relative)] = fmt.Sprintf("%x", sha256.Sum256(data))
		}
		return nil
	})
	if e != nil || len(cookies) == 0 {
		return nil, fmt.Errorf("owned bookie cookies missing")
	}
	identity["bookie_cookie_sha256"] = cookies
	return identity, nil
}

func backlogCheckIdentity(work string, before map[string]any) error {
	var now backlogBroker
	if e := closureRead(filepath.Join(work, "broker.json"), &now); e != nil {
		return e
	}
	identity, e := backlogIdentity(now)
	if e != nil {
		return e
	}
	previousJSON, e := json.Marshal(before)
	if e != nil {
		return e
	}
	currentJSON, e := json.Marshal(identity)
	if e != nil {
		return e
	}
	if !bytes.Equal(previousJSON, currentJSON) {
		return fmt.Errorf("broker storage, metadata, topic, subscription or bookie cookie identity changed")
	}
	return nil
}
