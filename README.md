# export-api: Tables to CSV or Excel

**[Example](https://sornisith.github.io/example/export-api)**

Downloads your rows as `.csv` or `.xlsx`.

## Configuration

```go
out := exportapi.New(exportapi.Config{Router: r, Auth: auth, Exports: []exportapi.Export{{
	Name:    "notes",
	Columns: []string{"id", "text"},
	Rows: exportapi.FromSQL(db.DB, dbtable.SQL(string(db.Dialect), "SELECT id, text FROM nz_notes WHERE user_id = ?"),
		func(u authapi.User) []any { return []any{u.ID} }),
}}})
err := out.Init()
```

### Config

| Field | Type | Default |
| --- | --- | --- |
| `Router` | `gin.IRouter` | required |
| `Auth` | `authapi.Authenticator` | required |
| `Exports` | `[]Export` | required |
| `Prefix` | `string` | `"/api/exports"` |
| `MaxRows` | `int` | `50000` |
| `Logger` | `*slog.Logger` | `slog.Default()` |

## Custom

```go
exportapi.Export{Name: "sales", Columns: cols, Rows: allSales, Allow: perms.Require("sales", "export")}
```

## API

- `New(config)`, `Init()`, `FromSQL(db, query, args)`

## Endpoints

| Method | Path | Returns |
| --- | --- | --- |
| `GET` | `/api/exports/:name?format=csv` | file (`csv` or `xlsx`) |

## Limits

- Without `Allow` every logged in user can download: `Rows` must return only their data.
- The file is built in memory.
- Numbers from Go number types stay numbers in Excel.

## Example

```sh
go run ./example # http://127.0.0.1:8082
```

- A demo login lets everyone in: for your own computer only.
