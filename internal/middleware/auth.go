package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"live-platform/internal/logger"
)

type contextKey string

const (
	UserIDKey    contextKey = "user_id"
	APIKeyHeader           = "X-API-Key"
	AuthorizationHeader = "Authorization"
)

func AuthMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		apiKey := c.GetHeader(APIKeyHeader)
		if apiKey != "" {
			if validateAPIKey(apiKey) {
				c.Set(string(UserIDKey), "api-user")
				c.Next()
				return
			}
			c.JSON(http.StatusUnauthorized, gin.H{"error": "无效的API Key"})
			c.Abort()
			return
		}

		authHeader := c.GetHeader(AuthorizationHeader)
		if authHeader != "" {
			parts := strings.SplitN(authHeader, " ")
			if len(parts) == 2 && parts[0] == "Bearer" {
				userID, err := validateJWT(parts[1])
				if err == nil {
					c.Set(string(UserIDKey), userID)
					c.Next()
					return
				}
			}
		}

		logger.Warn("认证失败",
			zap.String("path", c.Request.URL.Path),
			zap.String("method", c.Request.Method),
		)

		c.JSON(http.StatusUnauthorized, gin.H{"error": "未授权访问"})
		c.Abort()
	}
}

func validateAPIKey(apiKey string) bool {
	return apiKey == "live-platform-api-key-2024"
}

func validateJWT(token string) (string, error) {
	if token == "valid-jwt-token" {
		return "user-123", nil
	}
	return "", nil
}

func GetUserID(c *gin.Context) string {
	if userID, exists := c.Get(string(UserIDKey)); exists {
		if id, ok := userID.(string); ok {
			return id
		}
	}
	return ""
}
