package controllers

import (
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

// Keep the development server's allowlist narrow. The parent directory also
// contains database files, downloads and other machine-local data.
func mountPlay(r *gin.Engine, notices, encyclopedia bool) {
	const dir = ".local/field-draft/"
	const page = "web/play/island.html"
	if notices || encyclopedia {
		flags := strings.NewReplacer(
			`data-world-notices="false"`, `data-world-notices="`+strconv.FormatBool(notices)+`"`,
			`data-encyclopedia="false"`, `data-encyclopedia="`+strconv.FormatBool(encyclopedia)+`"`,
		)
		r.GET("/play/", func(c *gin.Context) {
			html, err := os.ReadFile(page)
			if err != nil {
				c.AbortWithStatus(http.StatusNotFound)
				return
			}
			c.Header("Cache-Control", "no-store")
			c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(flags.Replace(string(html))))
		})
	} else {
		r.Match([]string{http.MethodGet, http.MethodHead}, "/play/", func(c *gin.Context) {
			// The disabled page also carries feature flags. Don't reuse it after a restart.
			c.Header("Cache-Control", "no-store")
			c.File(page)
		})
	}
	if notices {
		mountPlayModule(r, "notices.mjs")
	}
	if encyclopedia {
		mountPlayModule(r, "encyclopedia.mjs")
	}
	r.StaticFile("/play/gold.js", "web/play/gold.js")
	r.StaticFile("/play/governance.js", "web/play/governance.js")
	r.StaticFile("/play/alliance.js", "web/play/alliance.js")
	r.StaticFile("/play/march.js", "web/play/march.js")
	r.StaticFile("/play/camps.js", "web/play/camps.js")
	r.StaticFile("/play/exploration.js", "web/play/exploration.js")
	r.StaticFile("/play/dispatch.js", "web/play/dispatch.js")
	r.StaticFile("/play/training.js", "web/play/training.js")
	r.StaticFile("/play/online.js", "web/play/online.js")
	r.StaticFile("/play/market.js", "web/play/market.js")
	r.StaticFile("/play/troop-transfer.js", "web/play/troop-transfer.js")
	r.StaticFile("/play/settlement.js", "web/play/settlement.js")
	for _, file := range []string{"island.js", "village.js", "world.js"} {
		r.StaticFile("/play/"+file, dir+file)
	}
	png := regexp.MustCompile("^[a-zA-Z0-9_-]+[.]png$")
	r.GET("/play/cc0/:name", func(c *gin.Context) {
		name := c.Param("name")
		if !png.MatchString(name) {
			c.AbortWithStatus(404)
			return
		}
		c.File(dir + "cc0/" + name)
	})
}

func mountPlayModule(r *gin.Engine, file string) {
	const dir = "/play/world-features/"
	r.GET(dir+file, func(c *gin.Context) {
		c.Header("Content-Type", "text/javascript; charset=utf-8")
		c.File("web" + dir + file)
	})
}

func (ctl Controller) Guide(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	w, ok := id(c, "world")
	if !ok {
		return
	}
	city, ok := id(c, "city")
	if !ok {
		return
	}
	out, err := ctl.Game.MistGuide(c.Request.Context(), w, playerID(c), city)
	respond(c, out, err)
}
