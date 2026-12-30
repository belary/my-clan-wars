package controllers

import "github.com/gin-gonic/gin"

const trainingRoute = "/api/v1/worlds/:world/cities/:city/training"

func allowedQuery(c *gin.Context) bool {
	if c.FullPath() == briefRoute {
		_, ok := briefQuery(c.Request.URL)
		return c.Request.Method == "GET" && ok
	}
	if c.FullPath() == marchRoute || c.FullPath() == reportRoute {
		return c.Request.Method == "GET" || c.Request.URL.RawQuery == ""
	}
	if c.Request.URL.RawQuery == "" || c.FullPath() == historyRoute {
		return true
	}
	for key := range c.Request.URL.Query() {
		switch c.FullPath() {
		case trainingRoute + "/preview":
			if key != "troop_code" && key != "quantity" {
				return false
			}
		case trainingRoute + "/result", governanceRoute + "/result":
			if key != "request_id" {
				return false
			}
		case marchRoute + "/preview":
			if key != "x" && key != "y" && key != "troop_code" && key != "quantity" {
				return false
			}
		case marchRoute + "/result":
			if key != "request_id" {
				return false
			}
		default:
			return false
		}
	}
	return c.FullPath() == trainingRoute+"/preview" || c.FullPath() == trainingRoute+"/result" ||
		c.FullPath() == marchRoute+"/preview" || c.FullPath() == marchRoute+"/result" || c.FullPath() == governanceRoute+"/result"
}
