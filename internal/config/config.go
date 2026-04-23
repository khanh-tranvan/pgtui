package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

const configDir = ".pgtui"
const configFile = "connections.json"

// Connection stores a saved database connection profile.
type Connection struct {
	Name     string `json:"name"`
	Host     string `json:"host"`
	Port     string `json:"port"`
	User     string `json:"user"`
	Password string `json:"password"`
	DBName   string `json:"dbname"`
	SSLMode  string `json:"sslmode"`
}

// Config holds all saved connections.
type Config struct {
	Connections []Connection `json:"connections"`
	LastUsed    string       `json:"last_used"` // name of last used connection
}

func configPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, configDir, configFile), nil
}

func baseDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, configDir), nil
}

// SaveQueries persists the editor content for a connection profile.
func SaveQueries(profileName, content string) error {
	base, err := baseDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(base, "queries")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	safe := sanitizeFilename(profileName)
	return os.WriteFile(filepath.Join(dir, safe+".sql"), []byte(content), 0600)
}

// LoadQueries reads the saved editor content for a connection profile.
func LoadQueries(profileName string) string {
	base, err := baseDir()
	if err != nil {
		return ""
	}
	safe := sanitizeFilename(profileName)
	data, err := os.ReadFile(filepath.Join(base, "queries", safe+".sql"))
	if err != nil {
		return ""
	}
	return string(data)
}

func sanitizeFilename(name string) string {
	replacer := strings.NewReplacer(
		"/", "_", "\\", "_", ":", "_", "*", "_",
		"?", "_", "\"", "_", "<", "_", ">", "_", "|", "_",
	)
	return replacer.Replace(name)
}

// CachedColumn represents a cached column.
type CachedColumn struct {
	Name     string `json:"name"`
	DataType string `json:"data_type"`
	Nullable bool   `json:"nullable"`
}

// CachedTable represents a cached table with its columns.
type CachedTable struct {
	Name    string         `json:"name"`
	Type    string         `json:"type"`
	Columns []CachedColumn `json:"columns,omitempty"`
}

// CachedSchema represents a cached schema with its tables.
type CachedSchema struct {
	Name   string        `json:"name"`
	Tables []CachedTable `json:"tables,omitempty"`
}

// CachedTree is the full cached sidebar tree for a connection.
type CachedTree struct {
	Schemas []CachedSchema `json:"schemas"`
}

// SaveTreeCache saves the sidebar tree for a connection.
func SaveTreeCache(profileName string, tree CachedTree) error {
	base, err := baseDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(base, "cache")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	data, err := json.Marshal(tree)
	if err != nil {
		return err
	}
	safe := sanitizeFilename(profileName)
	return os.WriteFile(filepath.Join(dir, safe+".json"), data, 0600)
}

// LoadTreeCache loads the cached sidebar tree for a connection.
func LoadTreeCache(profileName string) *CachedTree {
	base, err := baseDir()
	if err != nil {
		return nil
	}
	safe := sanitizeFilename(profileName)
	data, err := os.ReadFile(filepath.Join(base, "cache", safe+".json"))
	if err != nil {
		return nil
	}
	var tree CachedTree
	if err := json.Unmarshal(data, &tree); err != nil {
		return nil
	}
	return &tree
}

// Load reads the config file, returning an empty config if it doesn't exist.
func Load() (*Config, error) {
	path, err := configPath()
	if err != nil {
		return &Config{}, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &Config{}, nil
		}
		return nil, err
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return &Config{}, nil
	}
	return &cfg, nil
}

// Save writes the config to disk.
func (c *Config) Save() error {
	path, err := configPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0600)
}

// FindByName returns a connection by name, or nil if not found.
func (c *Config) FindByName(name string) *Connection {
	for i := range c.Connections {
		if c.Connections[i].Name == name {
			return &c.Connections[i]
		}
	}
	return nil
}

// Upsert adds or updates a connection by name.
func (c *Config) Upsert(conn Connection) {
	for i := range c.Connections {
		if c.Connections[i].Name == conn.Name {
			c.Connections[i] = conn
			return
		}
	}
	c.Connections = append(c.Connections, conn)
}

// Delete removes a connection by name.
func (c *Config) Delete(name string) {
	for i := range c.Connections {
		if c.Connections[i].Name == name {
			c.Connections = append(c.Connections[:i], c.Connections[i+1:]...)
			return
		}
	}
}

// Names returns all connection names.
func (c *Config) Names() []string {
	names := make([]string, len(c.Connections))
	for i, conn := range c.Connections {
		names[i] = conn.Name
	}
	return names
}
