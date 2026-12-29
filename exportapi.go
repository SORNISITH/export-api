// Package exportapi:
//
//	out := exportapi.New(exportapi.Config{Router: r, Auth: auth, Exports: []exportapi.Export{
//		{Name: "orders", Columns: []string{"id", "total"}, Rows: orderRows, Allow: admin},
//	}})
//	err := out.Init()
//
// Routes: GET /api/exports/:name?format=csv|xlsx
package exportapi

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	authapi "github.com/SORNISITH/auth-api"
	"github.com/gin-gonic/gin"
)

// Export [Public]: one table that can be downloaded.
type Export struct {
	Name    string                                                                     // "orders"
	Columns []string                                                                   // {"id", "total"}
	Rows    func(ctx context.Context, user authapi.User, add func(...any) error) error // rows this user may see
	Allow   gin.HandlerFunc                                                            // nil = every logged in user
}

// Config [Public]: settings and dependencies.
type Config struct {
	Router  gin.IRouter           // r, required
	Auth    authapi.Authenticator // auth, required
	Exports []Export              // []Export{{Name: "orders", ...}}, required
	Prefix  string                // "/api/exports" (default)
	MaxRows int                   // 50000 (default)
	Logger  *slog.Logger          // slog.Default() (default)
}

// Module [Public]: tables to CSV or Excel.
type Module struct{ config Config }

var goodName = regexp.MustCompile(`^[a-z0-9_-]{1,50}$`)

var errTooMany = errors.New("exportapi: too many rows")

// New [Public]: creates the module.
func New(config Config) *Module {
	if config.Prefix == "" {
		config.Prefix = "/api/exports"
	}
	if config.MaxRows <= 0 {
		config.MaxRows = 50000
	}
	if config.Logger == nil {
		config.Logger = slog.Default()
	}
	return &Module{config}
}

// Init [Public]: mounts one route for each export.
func (m *Module) Init() error {
	if m.config.Router == nil || m.config.Auth == nil || len(m.config.Exports) == 0 {
		return errors.New("export-api: Router, Auth and Exports are required")
	}
	seen := map[string]bool{}
	for _, e := range m.config.Exports {
		if !goodName.MatchString(e.Name) || seen[e.Name] || len(e.Columns) == 0 || e.Rows == nil {
			return fmt.Errorf("export-api: wrong export %q", e.Name)
		}
		seen[e.Name] = true
	}
	r := m.config.Router.Group(m.config.Prefix, m.config.Auth.RequireAuth())
	for _, e := range m.config.Exports {
		handlers := []gin.HandlerFunc{m.handleExport(e)}
		if e.Allow != nil {
			handlers = append([]gin.HandlerFunc{e.Allow}, handlers...)
		}
		r.GET("/"+e.Name, handlers...)
	}
	return nil
}

// FromSQL [Public]: Rows from a query, args picks the data of the user.
func FromSQL(db *sql.DB, query string, args func(authapi.User) []any) func(context.Context, authapi.User, func(...any) error) error {
	return func(ctx context.Context, user authapi.User, add func(...any) error) error {
		var values []any
		if args != nil {
			values = args(user)
		}
		rows, err := db.QueryContext(ctx, query, values...)
		if err != nil {
			return err
		}
		defer rows.Close()
		columns, err := rows.Columns()
		if err != nil {
			return err
		}
		for rows.Next() {
			row, targets := make([]any, len(columns)), make([]any, len(columns))
			for i := range row {
				targets[i] = &row[i]
			}
			if err := rows.Scan(targets...); err != nil {
				return err
			}
			if err := add(row...); err != nil {
				return err
			}
		}
		return rows.Err()
	}
}

// text [Private]: a value as text.
func text(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case []byte:
		return string(x)
	default:
		return fmt.Sprint(x)
	}
}

// isNumber [Private]: true for Go number types.
func isNumber(v any) bool {
	switch v.(type) {
	case int, int32, int64, uint, uint32, uint64, float32, float64:
		return true
	}
	return false
}

// writeCSV [Private]: writes rows as CSV that Excel reads as UTF-8.
func writeCSV(w io.Writer, rows [][]any) error {
	if _, err := io.WriteString(w, "\ufeff"); err != nil {
		return err
	}
	out := csv.NewWriter(w)
	for _, row := range rows {
		line := make([]string, len(row))
		for i, v := range row {
			line[i] = text(v)
			// Stops spreadsheet apps from running user text as a formula.
			if !isNumber(v) && line[i] != "" && strings.ContainsRune("=+-@\t\r", rune(line[i][0])) {
				line[i] = "'" + line[i]
			}
		}
		if err := out.Write(line); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

// writeXLSX [Private]: writes rows as a one sheet Excel file.
func writeXLSX(w io.Writer, rows [][]any) error {
	const head = `<?xml version="1.0" encoding="UTF-8"?>`
	const rel = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	const main = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
	var sheet bytes.Buffer
	sheet.WriteString(head + `<worksheet xmlns="` + main + `"><sheetData>`)
	for _, row := range rows {
		sheet.WriteString("<row>")
		for _, v := range row {
			if isNumber(v) {
				sheet.WriteString("<c><v>" + text(v) + "</v></c>")
				continue
			}
			sheet.WriteString(`<c t="inlineStr"><is><t xml:space="preserve">`)
			if err := xml.EscapeText(&sheet, []byte(text(v))); err != nil {
				return err
			}
			sheet.WriteString("</t></is></c>")
		}
		sheet.WriteString("</row>")
	}
	sheet.WriteString("</sheetData></worksheet>")
	files := [][2]string{
		{"[Content_Types].xml", head + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/></Types>`},
		{"_rels/.rels", head + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="` + rel + `/officeDocument" Target="xl/workbook.xml"/></Relationships>`},
		{"xl/workbook.xml", head + `<workbook xmlns="` + main + `" xmlns:r="` + rel + `"><sheets><sheet name="Sheet1" sheetId="1" r:id="rId1"/></sheets></workbook>`},
		{"xl/_rels/workbook.xml.rels", head + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="` + rel + `/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`},
		{"xl/worksheets/sheet1.xml", sheet.String()},
	}
	z := zip.NewWriter(w)
	for _, file := range files {
		f, err := z.Create(file[0])
		if err != nil {
			return err
		}
		if _, err := io.WriteString(f, file[1]); err != nil {
			return err
		}
	}
	return z.Close()
}

// handleExport [Route]: GET /api/exports/:name
func (m *Module) handleExport(e Export) gin.HandlerFunc {
	return func(c *gin.Context) {
		user, ok := m.config.Auth.CurrentUser(c)
		if !ok {
			c.Status(http.StatusUnauthorized)
			return
		}
		format := c.DefaultQuery("format", "csv")
		write, kind := writeCSV, "text/csv; charset=utf-8"
		switch format {
		case "csv":
		case "xlsx":
			write, kind = writeXLSX, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
		default:
			c.JSON(http.StatusBadRequest, gin.H{"error": "format is csv or xlsx"})
			return
		}
		header := make([]any, len(e.Columns))
		for i, name := range e.Columns {
			header[i] = name
		}
		rows := [][]any{header}
		err := e.Rows(c.Request.Context(), user, func(row ...any) error {
			if len(rows) > m.config.MaxRows {
				return errTooMany
			}
			if len(row) != len(e.Columns) {
				return errors.New("row has " + strconv.Itoa(len(row)) + " values")
			}
			rows = append(rows, append([]any(nil), row...))
			return nil
		})
		var file bytes.Buffer
		if err == nil {
			err = write(&file, rows)
		}
		if errors.Is(err, errTooMany) {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "too many rows"})
			return
		}
		if err != nil {
			m.config.Logger.Error("export-api", "export", e.Name, "error", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "something went wrong, try again"})
			return
		}
		c.Header("Content-Disposition", `attachment; filename="`+e.Name+"."+format+`"`)
		c.Data(http.StatusOK, kind, file.Bytes())
	}
}
