package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestRejectNUL(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(RejectNUL())
	r.POST("/x", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	cases := []struct {
		name, path, body string
		want             int
	}{
		{"clean json", "/x", `{"a":"b"}`, http.StatusNoContent},
		{"raw NUL byte", "/x", "{\"a\":\"b\x00c\"}", http.StatusBadRequest},
		{"escaped NUL", "/x", `{"a":"b\u0000c"}`, http.StatusBadRequest},
		{"NUL in query", "/x?q=a%00b", `{}`, http.StatusBadRequest},
		{"literal backslash-u text is not NUL", "/x", `{"a":"\\u0000"}`, http.StatusNoContent},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != tc.want {
			t.Errorf("%s: got %d want %d", tc.name, w.Code, tc.want)
		}
	}
}
