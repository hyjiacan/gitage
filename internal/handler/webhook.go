package handler

import (
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
)

const webhookBodyLimit = 5 << 20

func (h *Handler) webhookHandle(c *gin.Context) {
	if c.Request.Method != http.MethodPost {
		c.JSON(http.StatusMethodNotAllowed, gin.H{"code": "FAIL", "message": "Method Not Allowed"})
		return
	}
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, webhookBodyLimit+1))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": "FAIL", "message": "读取请求体失败"})
		return
	}
	if len(body) > webhookBodyLimit {
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"code": "FAIL", "message": "请求体过大"})
		return
	}
	res := h.Webhook.Handle(c.Request.Context(), c.Request.Header, c.Request.URL.RawQuery, body, clientIP(c))
	if res.Message == "" {
		c.JSON(res.Status, gin.H{"code": res.Code})
		return
	}
	c.JSON(res.Status, gin.H{"code": res.Code, "message": res.Message})
}
