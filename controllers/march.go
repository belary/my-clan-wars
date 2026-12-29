package controllers

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"

	"github.com/gin-gonic/gin"
	"my-clan-wars/services"
)

const marchRoute = "/api/v1/worlds/:world/cities/:city/marches"

func marchTarget(c *gin.Context) (services.MarchTarget, bool) {
	target, ok := trainingTarget(c)
	return services.MarchTarget(target), ok
}

func marchCoordinate(s string) (int, bool) {
	n, err := strconv.Atoi(s)
	return n, err == nil && strconv.Itoa(n) == s && n >= 0 && n < 128
}

func marchSelection(query url.Values) (services.MarchSelection, bool) {
	if len(query["x"]) != 1 || len(query["y"]) != 1 ||
		len(query["troop_code"]) != 1 || len(query["quantity"]) != 1 {
		return services.MarchSelection{}, false
	}
	x, okX := marchCoordinate(query.Get("x"))
	y, okY := marchCoordinate(query.Get("y"))
	quantity, okQ := decimal(query.Get("quantity"))
	sel := services.MarchSelection{X: x, Y: y, Code: query.Get("troop_code"), Quantity: quantity}
	if values, ok := query["mode"]; ok {
		if len(values) != 1 || values[0] == "" {
			return sel, false
		}
		sel.Mode = values[0]
		delete(query, "mode")
	}
	if values, ok := query["scout"]; ok {
		if len(values) != 1 || values[0] != "true" || quantity != 1 {
			return sel, false
		}
		sel.Scout = true
		delete(query, "scout")
	}
	if len(query) == 6 && len(query["target_type"]) == 1 && query.Get("target_type") == "resource" && len(query["resource_code"]) == 1 && query.Get("resource_code") != "" {
		sel.TargetType, sel.ResourceCode = "resource", query.Get("resource_code")
	} else if len(query) == 6 && len(query["target_type"]) == 1 && query.Get("target_type") == "camp" &&
		len(query["camp_code"]) == 1 && query.Get("camp_code") != "" {
		sel.TargetType, sel.CampCode = "camp", query.Get("camp_code")
	} else if len(query) != 4 {
		return sel, false
	}
	return sel, okX && okY && okQ
}

func (ctl Controller) MarchPreview(c *gin.Context) {
	t, ok := marchTarget(c)
	if !ok {
		return
	}
	query, queryErr := url.ParseQuery(c.Request.URL.RawQuery)
	sel, ok := marchSelection(query)
	if queryErr != nil || !ok {
		respond(c, nil, services.ErrInvalid)
		return
	}
	result, err := ctl.Game.MarchPreview(c.Request.Context(), t, sel)
	respond(c, result, err)
}

// Every field is scalar. Reject duplicate keys as well as unknown fields.
// Counts and IDs use decimal strings so a browser cannot round them.
func readMarchCommand(c *gin.Context) (services.MarchCommand, bool) {
	var cmd services.MarchCommand
	dec := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 16*1024))
	open, err := dec.Token()
	if err != nil || open != json.Delim('{') {
		return cmd, false
	}
	fields := make(map[string]bool, 8)
	var target, quantity string
	var x, y *int
	for dec.More() {
		key, err := dec.Token()
		name, ok := key.(string)
		if err != nil || !ok || fields[name] {
			return cmd, false
		}
		fields[name] = true
		var receiver any
		switch name {
		case "x":
			receiver = &x
		case "y":
			receiver = &y
		case "target_city_id":
			receiver = &target
		case "target_type":
			receiver = &cmd.TargetType
		case "mode":
			receiver = &cmd.Mode
		case "scout":
			receiver = &cmd.Scout
		case "resource_code":
			receiver = &cmd.ResourceCode
		case "camp_code":
			receiver = &cmd.CampCode
		case "troop_code":
			receiver = &cmd.Code
		case "quantity":
			receiver = &quantity
		case "request_id":
			receiver = &cmd.Request
		case "quote_version":
			receiver = &cmd.Version
		default:
			return cmd, false
		}
		if err := dec.Decode(receiver); err != nil {
			return cmd, false
		}
	}
	if close, err := dec.Token(); err != nil || close != json.Delim('}') || dec.Decode(new(any)) != io.EOF {
		return cmd, false
	}
	if x == nil || y == nil {
		return cmd, false
	}
	cmd.X, cmd.Y = *x, *y
	var okQuantity bool
	cmd.Quantity, okQuantity = decimal(quantity)
	if fields["mode"] {
		if cmd.Mode == "" {
			return cmd, false
		}
		delete(fields, "mode")
	}
	if fields["scout"] {
		if !cmd.Scout || cmd.Quantity != 1 {
			return cmd, false
		}
		delete(fields, "scout")
	}
	if cmd.TargetType == "resource" {
		return cmd, okQuantity && len(fields) == 8 && !fields["target_city_id"] && !fields["camp_code"] && cmd.ResourceCode != ""
	}
	if cmd.TargetType == "camp" {
		return cmd, okQuantity && len(fields) == 8 && !fields["target_city_id"] && cmd.CampCode != ""
	}
	var okTarget bool
	cmd.Target, okTarget = decimal(target)
	return cmd, okTarget && okQuantity && len(fields) == 7 && !fields["target_type"] && !fields["camp_code"]
}

func (ctl Controller) March(c *gin.Context) {
	t, ok := marchTarget(c)
	if !ok {
		return
	}
	cmd, ok := readMarchCommand(c)
	if !ok || c.Request.URL.RawQuery != "" {
		respond(c, nil, services.ErrInvalid)
		return
	}
	result, err := ctl.Game.March(c.Request.Context(), t, cmd)
	respond(c, result, err)
}

func (ctl Controller) MarchResult(c *gin.Context) {
	t, ok := marchTarget(c)
	if !ok {
		return
	}
	query, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err != nil || len(query) != 1 || len(query["request_id"]) != 1 {
		respond(c, nil, services.ErrInvalid)
		return
	}
	result, err := ctl.Game.MarchResult(c.Request.Context(), t, query.Get("request_id"))
	respond(c, result, err)
}
