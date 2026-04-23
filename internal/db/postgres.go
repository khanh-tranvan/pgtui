package db

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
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
	case []byte:
		if len(val) > 64 {
			return fmt.Sprintf("\\x%x... (%d bytes)", val[:32], len(val))
		}
		return fmt.Sprintf("\\x%x", val)
	case time.Time:
		return val.Format("2006-01-02 15:04:05")
	case string:
		return val
	default:
		return fmt.Sprintf("%v", val)
	}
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
