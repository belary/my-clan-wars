package controllers

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"

	"my-clan-wars/forms"
	"my-clan-wars/internal/sqlstats"
	"my-clan-wars/responses"
	"my-clan-wars/services"
)

const historyRoute = "/api/v1/worlds/:world/cities/:city/orders"

type Controller struct {
	Game *services.GameService
}

func routes(s *services.GameService, authenticate resolver, development bool) *gin.Engine {
	r := gin.New()
	if s.Observer != nil {
		r.Use(func(c *gin.Context) {
			start := time.Now()
			c.Next()
			s.Observer.Duration("http_"+c.Request.Method+" "+c.FullPath(), time.Since(start))
			if c.Writer.Status() >= 400 {
				s.Observer.Count("http_error")
			}
		})
	}
	r.Use(gin.Recovery())
	if development {
		mountPlay(r, s.WorldNotices != nil, s.EncyclopediaEnabled)
	}
	r.GET("/healthCheck", func(c *gin.Context) {
		if err := s.DB.PingContext(c.Request.Context()); err != nil {
			responses.FailCode(c, 503, "database unavailable", "database_unavailable", true)
			return
		}
		responses.Success(c, "ok")
	})
	ctl := Controller{Game: s}
	g := r.Group("/api/v1")
	g.Use(requirePlayer(authenticate, development))
	if s.WorldNotices != nil {
		g.GET(strings.TrimPrefix(briefRoute, "/api/v1"), briefHandler(s.WorldNotices))
	}
	if s.EncyclopediaEnabled {
		g.GET("/worlds/:world/cities/:city/encyclopedia", encyclopediaHandler(s))
	}
	if development && s.PlayWorld != 0 {
		g.POST("/worlds/:world/cities/:city/play-speed", ctl.PlaySpeed)
	}
	g.POST("/worlds/:world/join", ctl.Join)
	orders := g.Group("/worlds/:world/cities/:city/orders/:order")
	orders.GET("/finish-quote", ctl.Finish)
	orders.GET("/finish-result", ctl.Finish)
	orders.POST("/finish-now", ctl.Finish)
	g.GET("/worlds/:world/gold", ctl.Gold)
	g.GET("/worlds/:world/cities/:city", ctl.City)
	g.GET("/worlds/:world/cities/:city/orders", ctl.History)
	g.GET("/worlds/:world/cities/:city/guide", ctl.Guide)
	g.GET("/worlds/:world/cities/:city/exploration", ctl.Exploration)
	g.POST("/worlds/:world/cities/:city/exploration", ctl.StartExploration)
	g.POST("/worlds/:world/cities/:city/exploration/:discovery/choice", ctl.ChooseExploration)
	g.GET("/worlds/:world/cities/:city/governance/quote", ctl.GovernanceQuote)
	g.GET("/worlds/:world/cities/:city/governance/result", ctl.GovernanceResult)
	g.POST("/worlds/:world/cities/:city/governance", ctl.SwitchGovernance)
	g.GET("/worlds/:world/cities/:city/alliance", ctl.Alliance)
	g.POST("/worlds/:world/cities/:city/alliance", ctl.Alliance)
	g.POST("/worlds/:world/cities/:city/alliance/capital", ctl.AllianceCapital)
	g.GET("/worlds/:world/cities/:city/alliance/plans", ctl.Operations)
	g.POST("/worlds/:world/cities/:city/alliance/plans", ctl.Operations)
	g.POST("/worlds/:world/cities/:city/alliance/defense-requests", ctl.ChangeDefenseRequest)
	g.GET("/worlds/:world/cities/:city/alliance/plans/target", ctl.OperationTarget)
	g.GET("/worlds/:world/cities/:city/settlement", ctl.Settlement)
	g.POST("/worlds/:world/cities/:city/settlement", ctl.Settlement)
	g.POST("/worlds/:world/cities/:city/settlement/preview", ctl.PreviewSettlement)
	g.GET("/worlds/:world/cities/:city/reinforcements", ctl.Reinforcements)
	g.POST("/worlds/:world/cities/:city/reinforcements", ctl.Reinforcements)
	g.POST("/worlds/:world/cities/:city/reinforcements/preview", ctl.PreviewReinforcement)
	g.GET("/worlds/:world/cities/:city/market", ctl.Market)
	g.GET("/worlds/:world/cities/:city/market/target", ctl.MarketTarget)
	g.GET("/worlds/:world/cities/:city/market/offers", ctl.MarketOffers)
	g.POST("/worlds/:world/cities/:city/market/offers", ctl.MarketOffers)
	g.POST("/worlds/:world/cities/:city/market/offers/:offer/preview", ctl.MarketOffer)
	g.POST("/worlds/:world/cities/:city/market/offers/:offer/accept", ctl.MarketOffer)
	g.POST("/worlds/:world/cities/:city/market/offers/:offer/cancel", ctl.MarketOffer)
	g.POST("/worlds/:world/cities/:city/market/shipments", ctl.StartMarketShipment)
	g.GET("/worlds/:world/cities/:city/market/caravans", ctl.MarketCaravans)
	g.GET("/worlds/:world/cities/:city/market/result", ctl.MarketResult)
	g.POST("/worlds/:world/cities/:city/market/preview", ctl.PreviewMarket)
	g.POST("/worlds/:world/cities/:city/troop-transfers/preview", ctl.PreviewTroopTransfer)
	g.POST("/worlds/:world/cities/:city/troop-transfers", ctl.StartTroopTransfer)
	g.GET("/worlds/:world/cities/:city/troop-transfers", ctl.TroopTransfers)
	g.GET("/worlds/:world/cities/:city/training/options", ctl.TrainingOptions)
	g.GET("/worlds/:world/cities/:city/training/preview", ctl.TrainingPreview)
	g.GET("/worlds/:world/cities/:city/training/result", ctl.TrainingResult)
	g.POST("/worlds/:world/cities/:city/training", ctl.Train)
	g.GET("/worlds/:world/cities/:city/marches/preview", ctl.MarchPreview)
	g.GET("/worlds/:world/cities/:city/marches/incoming", ctl.IncomingMarches)
	g.GET("/worlds/:world/cities/:city/defense-overview", ctl.DefenseOverview)
	g.GET("/worlds/:world/cities/:city/marches/result", ctl.MarchResult)
	g.POST("/worlds/:world/cities/:city/marches", ctl.March)
	g.GET("/worlds/:world/cities/:city/battle-notifications", ctl.BattleNotifications)
	g.POST("/worlds/:world/cities/:city/battle-notifications/read", ctl.ReadBattleNotifications)
	for _, path := range []string{marchRoute, reportRoute} {
		relative := strings.TrimPrefix(path, "/api/v1")
		g.GET(relative, ctl.PrivateFeed)
		g.GET(relative+"/:entry", ctl.PrivateFeed)
	}
	g.POST("/worlds/:world/cities/:city/upgrades", ctl.Upgrade)
	g.POST("/worlds/:world/cities/:city/buildings", ctl.Build)
	return r
}

// Require exactly one JSON object, including when a second value follows a valid command.
func validBody(c *gin.Context, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 16*1024))
	dec.DisallowUnknownFields()
	return dec.Decode(dst) == nil && dec.Decode(new(any)) == io.EOF && binding.Validator.ValidateStruct(dst) == nil
}

func id(c *gin.Context, name string) (int64, bool) {
	v, e := strconv.ParseInt(c.Param(name), 10, 64)
	if e != nil || v <= 0 {
		responses.Fail(c, 400, "invalid "+name)
		return 0, false
	}
	return v, true
}

var gameErrors = []struct {
	cause     error
	status    int
	code      string
	retryable bool
}{
	{services.ErrPaymentUncertain, 503, "payment_uncertain", true},
	{services.ErrTrainingUncertain, 503, "training_uncertain", true},
	{services.ErrTrainingPending, 409, "training_pending", false},
	{services.ErrTrainingReceiptMissing, 404, "training_receipt_unavailable", true},
	{services.ErrTrainingDisabled, 409, "training_disabled", false},
	{services.ErrPrivateMissing, 404, "private_record_unavailable", false},
	{services.ErrFeedChanged, 409, "feed_changed", true},
	{services.ErrMarchDisabled, 409, "march_disabled", false},
	{services.ErrMarchProtected, 409, "march_target_protected", false},
	{services.ErrGatherBusy, 409, "gather_busy", false},
	{services.ErrGatherRecovering, 409, "gather_recovering", false},
	{services.ErrCampRecovering, 409, "camp_recovering", false},
	{services.ErrGovernanceWaiting, 409, "governance_waiting", false},
	{services.ErrGovernanceGoldDisabled, 409, "governance_gold_disabled", false},
	{services.ErrGovernanceReceiptMissing, 404, "governance_receipt_unavailable", true},
	{services.ErrExplorationUsed, 409, "exploration_used", false},
	{services.ErrExplorationTarget, 404, "exploration_target_unavailable", false},
	{services.ErrExplorationNotReady, 409, "exploration_not_ready", false},
	{services.ErrExplorationResolved, 409, "exploration_resolved", false},
	{services.ErrSeasonClosed, 409, "season_closed", false},
	{services.ErrSeasonFinalizing, 503, "season_finalizing", true},
	{services.ErrMarketOfferClosed, 409, "market_offer_closed", false},
	{services.ErrMarketRequired, 409, "market_required", false},
	{services.ErrTransferBusy, 409, "troop_transfer_busy", false},
	{services.ErrMarketMerchants, 409, "market_merchants", false},
	{services.ErrMarketProtected, 409, "market_protected", false},
	{services.ErrStrategicCitiesFull, 409, "strategic_cities_full", false},
	{services.ErrSiegeProtected, 409, "siege_protected", false},
	{services.ErrMarchCooldown, 409, "march_attack_cooldown", false},
	{services.ErrMarchFull, 409, "march_full", false},
	{services.ErrScoutProtected, 409, "scout_source_protected", false},
	{services.ErrMarchPending, 409, "march_pending", false},
	{services.ErrMarchTroops, 409, "insufficient_troops", false},
	{services.ErrMarchTarget, 404, "march_target_unavailable", false},
	{services.ErrMarchReceipt, 404, "march_receipt_unavailable", true},
	{services.ErrMarchUnknown, 503, "march_result_uncertain", true},
	{services.ErrFinishDisabled, 409, "finish_disabled", false},
	{services.ErrFinishType, 409, "unsupported_building", false},
	{services.ErrGoldFunds, 409, "insufficient_gold", false},
	{services.ErrQuoteChanged, 409, "quote_changed", false},
	{services.ErrDefenseWindow, 409, "defense_window", false},
	{services.ErrBalanceChanged, 409, "balance_changed", false},
	{context.DeadlineExceeded, 503, "database_timeout", true},
	{context.Canceled, 503, "database_timeout", true},
	{services.ErrInvalid, 400, "invalid_request", false},
	{services.ErrForbidden, 403, "forbidden", false},
	{services.ErrConflict, 409, "request_id_conflict", false},
	{services.ErrFunds, 409, "insufficient_resources", false},
	{services.ErrCacheGuard, 503, "city_cache_guard", true},
	{services.ErrClock, 503, "clock_unavailable", true},
	{services.ErrTime, 409, "clock_regression", true},
	{services.ErrPending, 409, "order_pending", false},
	{services.ErrUnavailable, 409, "world_unavailable", false},
	{services.ErrNameTaken, 409, "name_taken", false},
	{services.ErrSite, 409, "invalid_site", false},
	{services.ErrPrerequisite, 409, "missing_prerequisite", false},
	{services.ErrCrop, 409, "insufficient_crop", false},
	{services.ErrBlocked, 503, "queue_blocked", true},
	{services.ErrBacklog, 503, "queue_backlog", true},
}

func respond(c *gin.Context, result any, err error) {
	if err == nil {
		responses.Success(c, result)
		return
	}
	for _, e := range gameErrors {
		if errors.Is(err, e.cause) {
			if c.Request != nil {
				sqlstats.Reject(c.Request.Context(), e.code)
			}
			responses.FailCode(c, e.status, e.cause.Error(), e.code, e.retryable)
			return
		}
	}
	slog.Error("game request failed", "error", err)
	responses.FailCode(c, 500, "internal error", "internal_error", true)
}

func (ctl Controller) Gold(c *gin.Context) {
	w, ok := id(c, "world")
	if !ok {
		return
	}
	out, err := ctl.Game.Gold(c.Request.Context(), w, playerID(c))
	respond(c, out, err)
}

func (ctl Controller) Join(c *gin.Context) {
	w, ok := id(c, "world")
	if !ok {
		return
	}
	var f forms.JoinForm
	if !validBody(c, &f) {
		responses.Fail(c, 400, "invalid join payload")
		return
	}
	join := ctl.Game.Join
	if f.MistOnly {
		join = ctl.Game.JoinMist
	}
	out, err := join(c.Request.Context(), w, playerID(c), f.FactionID, f.Name)
	respond(c, out, err)
}
func (ctl Controller) PlaySpeed(c *gin.Context) {
	t, ok := trainingTarget(c)
	if !ok {
		return
	}
	var body struct {
		Speed int `json:"speed" binding:"required"`
	}
	if !validBody(c, &body) {
		respond(c, nil, services.ErrInvalid)
		return
	}
	if err := ctl.Game.SetPlaySpeed(c.Request.Context(), t, body.Speed); err != nil {
		respond(c, nil, err)
		return
	}
	ctl.City(c)
}

func (ctl Controller) City(c *gin.Context) {
	w, ok := id(c, "world")
	if !ok {
		return
	}
	city, ok := id(c, "city")
	if !ok {
		return
	}
	out, err := ctl.Game.City(c.Request.Context(), w, playerID(c), city)
	respond(c, out, err)
}
func (ctl Controller) History(c *gin.Context) {
	w, ok := id(c, "world")
	if !ok {
		return
	}
	city, ok := id(c, "city")
	if !ok {
		return
	}
	q, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err != nil {
		respond(c, nil, services.ErrInvalid)
		return
	}
	var before int64
	limit := 20
	for k, values := range q {
		if len(values) != 1 {
			respond(c, nil, services.ErrInvalid)
			return
		}
		v, e := strconv.ParseInt(values[0], 10, 64)
		if e != nil || v <= 0 || strconv.FormatInt(v, 10) != values[0] {
			respond(c, nil, services.ErrInvalid)
			return
		}
		switch k {
		case "before_id":
			before = v
		case "limit":
			if v > 100 {
				respond(c, nil, services.ErrInvalid)
				return
			}
			limit = int(v)
		default:
			respond(c, nil, services.ErrInvalid)
			return
		}
	}
	out, err := ctl.Game.History(c.Request.Context(), w, playerID(c), city, before, limit)
	respond(c, out, err)
}

func (ctl Controller) Build(c *gin.Context) {
	w, ok := id(c, "world")
	if !ok {
		return
	}
	city, ok := id(c, "city")
	if !ok {
		return
	}
	var f forms.BuildForm
	if !validBody(c, &f) {
		responses.Fail(c, 400, "invalid building payload")
		return
	}
	out, err := ctl.Game.Build(c.Request.Context(), w, playerID(c), city, services.SiteCommand{Slot: f.Slot, Code: f.Code, TargetLevel: f.TargetLevel}, f.RequestID)
	respond(c, out, err)
}

func (ctl Controller) Upgrade(c *gin.Context) {
	w, ok := id(c, "world")
	if !ok {
		return
	}
	city, ok := id(c, "city")
	if !ok {
		return
	}
	var f forms.UpgradeForm
	if !validBody(c, &f) {
		responses.Fail(c, 400, "invalid upgrade payload")
		return
	}
	out, err := ctl.Game.Upgrade(c.Request.Context(), w, playerID(c), city, f.BuildingID, f.RequestID)
	respond(c, out, err)
}
