package controllers

import (
	"net/url"
	"strconv"

	"github.com/gin-gonic/gin"
	"my-clan-wars/services"
)

const reportRoute = "/api/v1/worlds/:world/cities/:city/reports"

func feedParams(c *gin.Context) (services.FeedQuery, bool) {
	var q services.FeedQuery
	if raw := c.Param("entry"); raw != "" {
		id, ok := decimal(raw)
		q.ID = id
		return q, ok && id > 0 && c.Request.URL.RawQuery == ""
	}
	values, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err != nil {
		return q, false
	}
	q.Limit = 20
	for key, v := range values {
		if len(v) != 1 || v[0] == "" {
			return q, false
		}
		switch key {
		case "limit":
			n, err := strconv.Atoi(v[0])
			if err != nil || strconv.Itoa(n) != v[0] || n < 1 || n > 50 {
				return q, false
			}
			q.Limit = n
		case "cursor":
			q.Cursor = v[0]
		default:
			return q, false
		}
	}
	return q, true
}
func (ctl Controller) PrivateFeed(c *gin.Context) {
	t, ok := marchTarget(c)
	if !ok {
		return
	}
	q, ok := feedParams(c)
	if !ok {
		respond(c, nil, services.ErrInvalid)
		return
	}
	if c.FullPath() == marchRoute || c.FullPath() == marchRoute+"/:entry" {
		out, err := ctl.Game.Marches(c.Request.Context(), t, q)
		respond(c, out, err)
	} else {
		out, err := ctl.Game.Reports(c.Request.Context(), t, q)
		respond(c, out, err)
	}
}

func (ctl Controller) IncomingMarches(c *gin.Context) {
	t, ok := marchTarget(c)
	if !ok {
		return
	}
	out, err := ctl.Game.IncomingMarches(c.Request.Context(), t)
	respond(c, out, err)
}

func (ctl Controller) DefenseOverview(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	t, ok := marchTarget(c)
	if !ok {
		return
	}
	out, err := ctl.Game.DefenseOverview(c.Request.Context(), t)
	respond(c, out, err)
}

func (ctl Controller) BattleNotifications(c *gin.Context) {
	t, ok := marchTarget(c)
	if !ok {
		return
	}
	out, err := ctl.Game.BattleNotifications(c.Request.Context(), t)
	respond(c, out, err)
}

func (ctl Controller) ReadBattleNotifications(c *gin.Context) {
	t, ok := marchTarget(c)
	if !ok {
		return
	}
	var body struct {
		IDs []string `json:"report_ids" binding:"required,min=1,max=50"`
	}
	if !validBody(c, &body) {
		respond(c, nil, services.ErrInvalid)
		return
	}
	ids := make([]int64, 0, len(body.IDs))
	for _, raw := range body.IDs {
		id, valid := decimal(raw)
		if !valid || id == 0 {
			respond(c, nil, services.ErrInvalid)
			return
		}
		ids = append(ids, id)
	}
	err := ctl.Game.ReadBattleNotifications(c.Request.Context(), t, ids)
	respond(c, gin.H{"ok": err == nil}, err)
}
