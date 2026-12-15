
package config

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

type DBConfig struct {
	DatabaseURL       string
	Host              string
	Port              int
	ReadHost          string
	ReadPort          int
	User              string
	Password          string
	Name              string
	SSLMode           string
	MaxConns          int32
	MinConns          int32
	MaxConnLifetime   time.Duration
	MaxConnIdleTime   time.Duration
	HealthCheckPeriod time.Duration
	ConnectTimeout    time.Duration
	StatementTimeout  time.Duration
}

// DSN returns the primary database connection string.
func (d DBConfig) DSN() string {
	if d.DatabaseURL != "" {
		return d.DatabaseURL
	}

	u := &url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(d.User, d.Password),
		Host:   net.JoinHostPort(d.Host, strconv.Itoa(d.Port)),
		Path:   "/" + d.Name,
	}

	q := url.Values{}
	q.Set("sslmode", d.SSLMode)
	u.RawQuery = q.Encode()

	return u.String()
}

// ReadDSN returns the read-replica DSN.
// If no read replica is configured, it returns the primary DSN.
func (d DBConfig) ReadDSN() string {
	if d.ReadHost == "" {
		return d.DSN()
	}

	u, err := url.Parse(d.DSN())
	if err != nil {
		return d.DSN()
	}

	port := d.ReadPort
	if port <= 0 {
		port = d.Port
	}

	u.Host = net.JoinHostPort(d.ReadHost, strconv.Itoa(port))
	return u.String()
}

func (d DBConfig) HasReadReplica() bool {
	return strings.TrimSpace(d.ReadHost) != ""
}

type Config struct {
	Env          string
	Port         int
	MetricsToken string
	DB           DBConfig

	JWT struct {
		Secret         string
		AllowedIssuers []string
	}

	AuthService struct {
		BaseURL        string
		InternalSecret string
	}

	Encryption struct {
		MasterKey string
		HMACKey   string
		KeyID     string
	}

	CORSOrigins []string
}

func (c *Config) IsProduction() bool {
	return c.Env == "production"
}

func Load() (*Config, error) {
	_ = godotenv.Load()

	cfg := &Config{
		Env:          getEnv("APP_ENV", "development"),
		Port:         getEnvInt("PORT", 8082),
		MetricsToken: strings.TrimSpace(os.Getenv("METRICS_TOKEN")),
	}

	databaseURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if databaseURL == "" {
		return nil, fmt.Errorf("DATABASE_URL is required")
	}

	dbURL, err := url.Parse(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("invalid DATABASE_URL: %w", err)
	}

	if dbURL.Scheme != "postgres" && dbURL.Scheme != "postgresql" {
		return nil, fmt.Errorf("DATABASE_URL must use postgres or postgresql scheme")
	}

	if dbURL.Hostname() == "" {
		return nil, fmt.Errorf("DATABASE_URL must contain a database host")
	}

	if dbURL.User == nil {
		return nil, fmt.Errorf("DATABASE_URL must contain database credentials")
	}

	dbName := strings.TrimPrefix(dbURL.Path, "/")
	if dbName == "" {
		return nil, fmt.Errorf("DATABASE_URL must contain a database name")
	}

	dbPort := 5432
	if portText := dbURL.Port(); portText != "" {
		dbPort, err = strconv.Atoi(portText)
		if err != nil || dbPort < 1 || dbPort > 65535 {
			return nil, fmt.Errorf("invalid database port in DATABASE_URL")
		}
	}

	password, _ := dbURL.User.Password()

	sslMode := dbURL.Query().Get("sslmode")
	if sslMode == "" {
		sslMode = "disable"
	}

	maxConns := getEnvInt("DB_MAX_CONNS", 30)
	minConns := getEnvInt("DB_MIN_CONNS", 5)

	if maxConns < 1 {
		return nil, fmt.Errorf("DB_MAX_CONNS must be greater than zero")
	}
	if minConns < 0 || minConns > maxConns {
		return nil, fmt.Errorf("DB_MIN_CONNS must be between 0 and DB_MAX_CONNS")
	}

	cfg.DB = DBConfig{
		DatabaseURL:       databaseURL,
		Host:              dbURL.Hostname(),
		Port:              dbPort,
		ReadHost:          getEnv("DB_READ_HOST", ""),
		ReadPort:          getEnvInt("DB_READ_PORT", dbPort),
		User:              dbURL.User.Username(),
		Password:          password,
		Name:              dbName,
		SSLMode:           sslMode,
		MaxConns:          int32(maxConns),
		MinConns:          int32(minConns),
		MaxConnLifetime:   30 * time.Minute,
		MaxConnIdleTime:   5 * time.Minute,
		HealthCheckPeriod: 1 * time.Minute,
		ConnectTimeout:    5 * time.Second,
		StatementTimeout:  5 * time.Second,
	}

	cfg.JWT.Secret = strings.TrimSpace(os.Getenv("JWT_SECRET"))
	if cfg.JWT.Secret == "" {
		return nil, fmt.Errorf("JWT_SECRET is required")
	}

	cfg.JWT.AllowedIssuers = splitCSV(
		getEnv("JWT_ALLOWED_ISSUERS", "mbison-auth,mr-store-api"),
	)

	cfg.AuthService.BaseURL = strings.TrimRight(
		getEnv("AUTH_SERVICE_URL", "http://mbison-auth:8081"),
		"/",
	)
	cfg.AuthService.InternalSecret = strings.TrimSpace(
		os.Getenv("INTERNAL_AUTH_SECRET"),
	)

	cfg.Encryption.MasterKey = os.Getenv("ENCRYPTION_MASTER_KEY")
	cfg.Encryption.HMACKey = os.Getenv("ENCRYPTION_HMAC_KEY")
	cfg.Encryption.KeyID = os.Getenv("ENCRYPTION_KEY_ID")

	cfg.CORSOrigins = splitCSV(os.Getenv("CORS_ORIGINS"))

	return cfg, nil
}

func getEnv(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

func getEnvInt(k string, def int) int {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func splitCSV(s string) []string {
	var out []string

	for _, p := range strings.Split(s, ",") {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}

	return out
}
