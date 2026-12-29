package exportapi

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	authapi "github.com/SORNISITH/auth-api"
	"github.com/gin-gonic/gin"
	_ "modernc.org/sqlite"
)

type fakeAuth struct{}

func (fakeAuth) CurrentUser(c *gin.Context) (authapi.User, bool) {
	id := c.GetHeader("X-User")
	return authapi.User{ID: id}, id != ""
}

func (fakeAuth) InjectUser() gin.HandlerFunc { return func(*gin.Context) {} }

func (f fakeAuth) RequireAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		if _, ok := f.CurrentUser(c); !ok {
			c.AbortWithStatus(http.StatusUnauthorized)
		}
	}
}

func call(r *gin.Engine, method, path, body string, headers ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func open(t *testing.T) *sql.DB {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	return db
}

func TestExport(t *testing.T) {
	r := gin.New()
	m := New(Config{Router: r, Auth: fakeAuth{}, MaxRows: 1, Exports: []Export{{Name: "orders", Columns: []string{"name", "total"},
		Rows: func(_ context.Context, u authapi.User, add func(...any) error) error { return add("=1+1<"+u.ID, -5) }}}})
	if err := m.Init(); err != nil {
		t.Fatal(err)
	}
	if w := call(r, "GET", "/api/exports/orders", ""); w.Code != 401 {
		t.Fatal(w.Code)
	}
	w := call(r, "GET", "/api/exports/orders", "", "X-User", "ann")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "'=1+1<ann,-5") {
		t.Fatal(w.Code, w.Body.String())
	}
	w = call(r, "GET", "/api/exports/orders?format=xlsx", "", "X-User", "ann")
	if _, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len())); err != nil {
		t.Fatal(err)
	}
}
