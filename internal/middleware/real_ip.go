package middleware

import (
	"net"
	"strings"

	"github.com/gin-gonic/gin"
)

const RealIPKey = "real_ip"

func RealIPMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		ip := extractRealIP(c)
		c.Set(RealIPKey, ip)
		c.Next()
	}
}

func extractRealIP(c *gin.Context) string {
	headers := []string{
		"X-Forwarded-For",
		"X-Real-IP",
		"X-Cluster-Client-IP",
	}

	for _, header := range headers {
		value := c.GetHeader(header)
		if value != "" {
			ips := strings.Split(value, ",")
			for _, ip := range ips {
				ip = strings.TrimSpace(ip)
				if net.ParseIP(ip) != nil {
					return ip
				}
			}
		}
	}

	remoteIP, _, err := net.SplitHostPort(c.Request.RemoteAddr)
	if err != nil {
		return c.Request.RemoteAddr
	}
	return remoteIP
}

func GetRealIP(c *gin.Context) string {
	if ip, exists := c.Get(RealIPKey); exists {
		if realIP, ok := ip.(string); ok {
			return realIP
		}
	}
	return c.ClientIP()
}
