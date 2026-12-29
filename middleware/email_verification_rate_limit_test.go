package middleware

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/require"
)

func TestEmailVerificationRateLimitMemory_LimitsSameEmailAcrossIPs(t *testing.T) {
	gin.SetMode(gin.TestMode)

	originRedisEnabled := common.RedisEnabled
	common.RedisEnabled = false
	// Reset the package limiter without copying its embedded sync.Mutex.
	inMemoryRateLimiter = common.InMemoryRateLimiter{}
	t.Cleanup(func() {
		common.RedisEnabled = originRedisEnabled
		inMemoryRateLimiter = common.InMemoryRateLimiter{}
	})

	router := gin.New()
	router.GET("/verification", EmailVerificationRateLimit(), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"success": true})
	})

	for i := 0; i < EmailVerificationEmailMaxRequests; i++ {
		recorder := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/verification?email=Spam%40Example.com", nil)
		req.RemoteAddr = fmt.Sprintf("203.0.113.%d:12345", i+1)
		router.ServeHTTP(recorder, req)
		require.Equal(t, http.StatusOK, recorder.Code)
	}

	recorder := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/verification?email=spam%40example.com", nil)
	req.RemoteAddr = "203.0.113.99:12345"
	router.ServeHTTP(recorder, req)

	require.Equal(t, http.StatusTooManyRequests, recorder.Code)
}

func TestEmailVerificationRateLimitMemory_CanonicalizesGmailVariantsAcrossIPs(t *testing.T) {
	gin.SetMode(gin.TestMode)

	originRedisEnabled := common.RedisEnabled
	common.RedisEnabled = false
	inMemoryRateLimiter = common.InMemoryRateLimiter{}
	t.Cleanup(func() {
		common.RedisEnabled = originRedisEnabled
		inMemoryRateLimiter = common.InMemoryRateLimiter{}
	})

	router := gin.New()
	router.GET("/verification", EmailVerificationRateLimit(), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"success": true})
	})

	variants := []string{
		"first.last%40gmail.com",
		"f.i.r.s.t.l.a.s.t%40gmail.com",
		"firstlast%2Bpromo%40googlemail.com",
	}
	require.Len(t, variants, EmailVerificationEmailMaxRequests)
	for i, encodedEmail := range variants {
		recorder := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/verification?email="+encodedEmail, nil)
		req.RemoteAddr = fmt.Sprintf("203.0.113.%d:12345", i+10)
		router.ServeHTTP(recorder, req)
		require.Equal(t, http.StatusOK, recorder.Code)
	}

	recorder := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/verification?email=FIRSTLAST%40gmail.com", nil)
	req.RemoteAddr = "203.0.113.99:12345"
	router.ServeHTTP(recorder, req)
	require.Equal(t, http.StatusTooManyRequests, recorder.Code)
}

func TestEmailVerificationRateLimitMemory_KeepsNonGmailDotsDistinct(t *testing.T) {
	gin.SetMode(gin.TestMode)

	originRedisEnabled := common.RedisEnabled
	common.RedisEnabled = false
	inMemoryRateLimiter = common.InMemoryRateLimiter{}
	t.Cleanup(func() {
		common.RedisEnabled = originRedisEnabled
		inMemoryRateLimiter = common.InMemoryRateLimiter{}
	})

	router := gin.New()
	router.GET("/verification", EmailVerificationRateLimit(), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"success": true})
	})

	for i := 0; i < EmailVerificationEmailMaxRequests; i++ {
		recorder := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/verification?email=first.last%40outlook.com", nil)
		req.RemoteAddr = fmt.Sprintf("198.51.100.%d:12345", i+1)
		router.ServeHTTP(recorder, req)
		require.Equal(t, http.StatusOK, recorder.Code)
	}

	// Outlook treats dotted and undotted local parts as distinct mailboxes.
	recorder := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/verification?email=firstlast%40outlook.com", nil)
	req.RemoteAddr = "198.51.100.99:12345"
	router.ServeHTTP(recorder, req)
	require.Equal(t, http.StatusOK, recorder.Code)
}

func TestEmailVerificationRateLimitRedisSharesIPAndMailbox(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	oldRedis, oldClient := common.RedisEnabled, common.RDB
	common.RedisEnabled, common.RDB = true, client
	t.Cleanup(func() {
		common.RedisEnabled, common.RDB = oldRedis, oldClient
		require.NoError(t, client.Close())
	})
	router := gin.New()
	router.GET("/verification", EmailVerificationRateLimit(), func(c *gin.Context) { c.Status(http.StatusOK) })
	request := func(email string) int {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/verification?email="+email, nil))
		return recorder.Code
	}
	require.Equal(t, http.StatusOK, request("first.last@gmail.com"))
	require.Equal(t, http.StatusOK, request("FirstLast@googlemail.com"))
	// The IP-only limit has expired, but IP + mailbox still applies.
	server.FastForward(31 * time.Second)
	require.Equal(t, http.StatusTooManyRequests, request("f.irstlast@gmail.com"))
	require.Equal(t, http.StatusOK, request("another.user@gmail.com"))
}
