// Demo of export-api: go run ./example, then open http://127.0.0.1:8082
package main

import (
	"database/sql"
	_ "embed"
	"html/template"
	"log"
	"net/http"

	authapi "github.com/SORNISITH/auth-api"
	exportapi "github.com/SORNISITH/export-api"
	themeui "github.com/SORNISITH/theme-ui"
	"github.com/gin-gonic/gin"
	_ "modernc.org/sqlite"
)

//go:embed index.html
var pageText string

var page = template.Must(template.New("page").Parse(pageText))

// demoAuth [Private]: everyone is the user "demo", never use it in a real app.
type demoAuth struct{}

// CurrentUser [Private]: the demo user.
func (demoAuth) CurrentUser(*gin.Context) (authapi.User, bool) {
	return authapi.User{ID: "demo"}, true
}

// InjectUser [Private]: does nothing.
func (demoAuth) InjectUser() gin.HandlerFunc { return func(*gin.Context) {} }

// RequireAuth [Private]: lets everyone pass.
func (demoAuth) RequireAuth() gin.HandlerFunc { return func(*gin.Context) {} }

// check [Private]: stops the demo on a setup error.
func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func main() {
	db, err := sql.Open("sqlite", ":memory:")
	check(err)
	db.SetMaxOpenConns(1)
	r := gin.Default()
	check(themeui.New(themeui.Config{Router: r, Pick: func(c *gin.Context) themeui.Theme {
		name, _ := c.Cookie("theme")
		theme, _ := themeui.Find(name)
		return theme
	}}).Init())
	r.GET("/", func(c *gin.Context) {
		if name, set := c.GetQuery("theme"); set {
			if theme, ok := themeui.Find(name); ok {
				c.SetCookie("theme", theme.Name, 0, "/", "", false, true)
			} else {
				c.SetCookie("theme", "", -1, "/", "", false, true)
			}
			c.Redirect(http.StatusSeeOther, "/")
			return
		}
		name, _ := c.Cookie("theme")
		theme, _ := themeui.Find(name)
		c.Header("Content-Type", "text/html; charset=utf-8")
		if err := page.Execute(c.Writer, gin.H{"Themes": themeui.Themes, "Theme": theme}); err != nil {
			log.Print(err)
		}
	})
	_, err = db.Exec("CREATE TABLE orders (customer TEXT, total REAL); INSERT INTO orders VALUES ('Dara', 12.5), ('Sokha', 8)")
	check(err)
	out := exportapi.New(exportapi.Config{Router: r, Auth: demoAuth{}, Exports: []exportapi.Export{{
		Name: "orders", Columns: []string{"customer", "total"},
		Rows: exportapi.FromSQL(db, "SELECT customer, total FROM orders", nil),
	}}})
	check(out.Init())
	r.POST("/orders", func(c *gin.Context) {
		_, err := db.ExecContext(c.Request.Context(), "INSERT INTO orders VALUES (?, 3)", c.PostForm("customer"))
		if err != nil {
			c.Status(http.StatusInternalServerError)
			return
		}
		c.Redirect(http.StatusSeeOther, "/")
	})
	check(r.Run("127.0.0.1:8082"))
}
