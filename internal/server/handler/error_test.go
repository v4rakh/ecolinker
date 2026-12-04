package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"git.myservermanager.com/varakh/ecolinker/internal/api"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestRequestBodyLimit(t *testing.T) {
	e := gin.New()
	e.POST("/", func(c *gin.Context) {
		var req api.CreateDeviceRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			AbortWithValidatorPayload(c, err)
			return
		}
		c.Status(http.StatusOK)
	})
	h := http.MaxBytesHandler(e, 100)

	tests := map[string]struct {
		label string
		want  int
	}{
		"within limit": {"label", http.StatusOK},
		"invalid":      {"", http.StatusBadRequest},
		"too large":    {strings.Repeat("x", 200), http.StatusRequestEntityTooLarge},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"sn":"1","kind":"other","label":"`+tt.label+`"}`)))
			require.Equal(t, tt.want, rec.Code)
		})
	}
}
