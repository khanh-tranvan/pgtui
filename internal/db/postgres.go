package db

import (
	"context"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const MaxRows = 1000

// Cell represents a single value in a query result.
type Cell struct {
	Display string
	IsNull  bool
}

// Column holds metadata about a result column.
type Column struct {
	Name string
}

// QueryResult holds the output of a query execution.
type QueryResult struct {
	Columns    []Column
	Rows       [][]Cell
	CommandTag string
	Duration   time.Duration
	Truncated  bool // true if rows were capped at MaxRows
}

// DB wraps a single PostgreSQL connection for interactive use.
type DB struct {
	conn   *pgx.Conn
	dsn    string
	cancel context.CancelFunc
}

// Connect opens a single connection to PostgreSQL.
func Connect(ctx context.Context, dsn string) (*DB, error) {
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("connection failed: %w", err)
	}
	return &DB{conn: conn, dsn: dsn}, nil
}

// Close closes the connection.
func (d *DB) Close(ctx context.Context) {
	if d.conn != nil {
		_ = d.conn.Close(ctx)
	}
}

// DSN returns the connection string.
func (d *DB) DSN() string {
	return d.dsn
}

// CancelQuery cancels the currently running query, if any.
func (d *DB) CancelQuery() {
	if d.cancel != nil {
		d.cancel()
	}
}

// Exec executes a SQL statement and returns a QueryResult.
func (d *DB) Exec(ctx context.Context, sql string) (*QueryResult, error) {
	ctx, cancel := context.WithCancel(ctx)
	d.cancel = cancel
	defer func() {
		cancel()
		d.cancel = nil
	}()

	start := time.Now()
	rows, err := d.conn.Query(ctx, sql)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	// Build columns
	fields := rows.FieldDescriptions()
	columns := make([]Column, len(fields))
	for i, f := range fields {
		columns[i] = Column{Name: string(f.Name)}
	}

	// Read rows
	var resultRows [][]Cell
	truncated := false
	for rows.Next() {
		if len(resultRows) >= MaxRows {
			truncated = true
			break
		}
		values, err := rows.Values()
		if err != nil {
			return nil, fmt.Errorf("reading row: %w", err)
		}
		cells := make([]Cell, len(values))
		for i, v := range values {
			if v == nil {
				cells[i] = Cell{Display: "NULL", IsNull: true}
			} else {
				cells[i] = Cell{Display: formatValue(v), IsNull: false}
			}
		}
		resultRows = append(resultRows, cells)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	tag := rows.CommandTag().String()

	return &QueryResult{
		Columns:    columns,
		Rows:       resultRows,
		CommandTag: tag,
		Duration:   time.Since(start),
		Truncated:  truncated,
	}, nil
}

func formatValue(v interface{}) string {
	switch val := v.(type) {
	case pgtype.Numeric:
		return formatNumeric(val)
	case *pgtype.Numeric:
		return formatNumeric(*val)
	case pgtype.Int2:
		return fmt.Sprintf("%d", val.Int16)
	case pgtype.Int4:
		return fmt.Sprintf("%d", val.Int32)
	case pgtype.Int8:
		return fmt.Sprintf("%d", val.Int64)
	case pgtype.Float4:
		return fmt.Sprintf("%g", val.Float32)
	case pgtype.Float8:
		return fmt.Sprintf("%g", val.Float64)
	case pgtype.Bool:
		return fmt.Sprintf("%t", val.Bool)
	case pgtype.Text:
		return val.String
	case pgtype.UUID:
		return fmt.Sprintf("%x-%x-%x-%x-%x", val.Bytes[0:4], val.Bytes[4:6], val.Bytes[6:8], val.Bytes[8:10], val.Bytes[10:16])
	case pgtype.Date:
		return val.Time.Format("2006-01-02")
	case pgtype.Timestamp:
		return val.Time.Format("2006-01-02 15:04:05")
	case pgtype.Timestamptz:
		return val.Time.Format("2006-01-02 15:04:05-07")
	case pgtype.Interval:
		return formatInterval(val)
	case []byte:
		if len(val) > 64 {
			return fmt.Sprintf("\\x%x... (%d bytes)", val[:32], len(val))
		}
		return fmt.Sprintf("\\x%x", val)
	case time.Time:
		return val.Format("2006-01-02 15:04:05")
	case string:
		return val
	case int16:
		return fmt.Sprintf("%d", val)
	case int32:
		return fmt.Sprintf("%d", val)
	case int64:
		return fmt.Sprintf("%d", val)
	case float32:
		return fmt.Sprintf("%g", val)
	case float64:
		return fmt.Sprintf("%g", val)
	case bool:
		return fmt.Sprintf("%t", val)
	default:
		return fmt.Sprintf("%v", val)
	}
}

func formatNumeric(n pgtype.Numeric) string {
	if !n.Valid {
		return "NULL"
	}
	if n.NaN {
		return "NaN"
	}
	if n.InfinityModifier == pgtype.Infinity {
		return "Infinity"
	}
	if n.InfinityModifier == pgtype.NegativeInfinity {
		return "-Infinity"
	}
	if n.Int == nil {
		return "0"
	}
	if n.Exp == 0 {
		return n.Int.String()
	}
	if n.Exp > 0 {
		mul := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(n.Exp)), nil)
		result := new(big.Int).Mul(n.Int, mul)
		return result.String()
	}
	// Negative exponent: insert decimal point
	s := n.Int.String()
	neg := ""
	if s[0] == '-' {
		neg = "-"
		s = s[1:]
	}
	pos := len(s) + int(n.Exp)
	if pos <= 0 {
		return neg + "0." + strings.Repeat("0", -pos) + s
	}
	return neg + s[:pos] + "." + s[pos:]
}

func formatInterval(iv pgtype.Interval) string {
	parts := []string{}
	if iv.Months != 0 {
		years := iv.Months / 12
		months := iv.Months % 12
		if years != 0 {
			parts = append(parts, fmt.Sprintf("%d years", years))
		}
		if months != 0 {
			parts = append(parts, fmt.Sprintf("%d mons", months))
		}
	}
	if iv.Days != 0 {
		parts = append(parts, fmt.Sprintf("%d days", iv.Days))
	}
	if iv.Microseconds != 0 {
		d := time.Duration(iv.Microseconds) * time.Microsecond
		parts = append(parts, d.String())
	}
	if len(parts) == 0 {
		return "00:00:00"
	}
	return strings.Join(parts, " ")
}

// BuildDSN constructs a PostgreSQL connection string from individual fields.
func BuildDSN(host, port, user, password, dbname, sslmode string) string {
	if sslmode == "" {
		sslmode = "prefer"
	}
	parts := []string{}
	if host != "" {
		parts = append(parts, fmt.Sprintf("host=%s", host))
	}
	if port != "" {
		parts = append(parts, fmt.Sprintf("port=%s", port))
	}
	if user != "" {
		parts = append(parts, fmt.Sprintf("user=%s", user))
	}
	if password != "" {
		parts = append(parts, fmt.Sprintf("password=%s", password))
	}
	if dbname != "" {
		parts = append(parts, fmt.Sprintf("dbname=%s", dbname))
	}
	parts = append(parts, fmt.Sprintf("sslmode=%s", sslmode))
	return strings.Join(parts, " ")
}

// TableInfo holds metadata about a database table or view.
type TableInfo struct {
	Name string
	Type string // "BASE TABLE" or "VIEW"
}

// ColumnInfo holds metadata about a table column.
type ColumnInfo struct {
	Name     string
	DataType string
	Nullable bool
}

// ListSchemas returns non-system schemas in the database.
func (d *DB) ListSchemas(ctx context.Context) ([]string, error) {
	rows, err := d.conn.Query(ctx, `
		SELECT schema_name
		FROM information_schema.schemata
		WHERE schema_name NOT LIKE 'pg_%'
		  AND schema_name != 'information_schema'
		ORDER BY schema_name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var schemas []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		schemas = append(schemas, s)
	}
	return schemas, rows.Err()
}

// ListTables returns tables and views in a schema.
func (d *DB) ListTables(ctx context.Context, schema string) ([]TableInfo, error) {
	rows, err := d.conn.Query(ctx, `
		SELECT table_name, table_type
		FROM information_schema.tables
		WHERE table_schema = $1
		ORDER BY table_name`, schema)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var tables []TableInfo
	for rows.Next() {
		var t TableInfo
		if err := rows.Scan(&t.Name, &t.Type); err != nil {
			return nil, err
		}
		tables = append(tables, t)
	}
	return tables, rows.Err()
}

// ListColumns returns columns for a table.
func (d *DB) ListColumns(ctx context.Context, schema, table string) ([]ColumnInfo, error) {
	rows, err := d.conn.Query(ctx, `
		SELECT column_name, data_type, is_nullable
		FROM information_schema.columns
		WHERE table_schema = $1 AND table_name = $2
		ORDER BY ordinal_position`, schema, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var columns []ColumnInfo
	for rows.Next() {
		var c ColumnInfo
		var nullable string
		if err := rows.Scan(&c.Name, &c.DataType, &nullable); err != nil {
			return nil, err
		}
		c.Nullable = nullable == "YES"
		columns = append(columns, c)
	}
	return columns, rows.Err()
}
