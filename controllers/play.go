package controllers

import (
	"regexp"

	"github.com/gin-gonic/gin"
)

// Keep the development server's allowlist narrow. The parent directory also
// contains database files, downloads and other machine-local data.
func mountPlay(r *gin.Engine) {
	const dir = ".local/field-draft/"
	r.StaticFile("/play/", "web/play/island.html")
	r.StaticFile("/play/gold.js", "web/play/gold.js")
	r.StaticFile("/play/march.js", "web/play/march.js")
	r.StaticFile("/play/dispatch.js", "web/play/dispatch.js")
	r.StaticFile("/play/training.js", "web/play/training.js")
	r.StaticFile("/play/online.js", "web/play/online.js")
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

func (ctl Controller) Guide(c *gin.Context) {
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
