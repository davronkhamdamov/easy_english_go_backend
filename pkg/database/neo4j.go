package database

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/neo4j/neo4j-go-driver/v5/neo4j"
)

// Neo4jConfig holds the Neo4j Aura connection settings. The gateway only uses
// this path when NEO4J_URI is set; local development keeps its existing
// PostgreSQL/memory repositories by default.
type Neo4jConfig struct {
	URI                string        `json:"uri"`
	Username           string        `json:"username"`
	Password           string        `json:"-"`
	Database           string        `json:"database"`
	HealthCheckTimeout time.Duration `json:"health_check_timeout"`
}

// DefaultNeo4jConfig reads the VPS Aura settings from the environment.
func DefaultNeo4jConfig() Neo4jConfig {
	return Neo4jConfig{
		URI:                os.Getenv("NEO4J_URI"),
		Username:           getEnvOrDefault("NEO4J_USERNAME", "neo4j"),
		Password:           os.Getenv("NEO4J_PASSWORD"),
		Database:           getEnvOrDefault("NEO4J_DATABASE", "neo4j"),
		HealthCheckTimeout: getEnvDurationOrDefault("NEO4J_HEALTH_CHECK_TIMEOUT", 5*time.Second),
	}
}

// Enabled reports whether the gateway should use its Neo4j repositories.
func (c Neo4jConfig) Enabled() bool {
	return c.URI != ""
}

// Validate checks the settings required for an Aura connection.
func (c Neo4jConfig) Validate() error {
	if c.URI == "" {
		return fmt.Errorf("NEO4J_URI is required")
	}
	if c.Username == "" || c.Password == "" {
		return fmt.Errorf("NEO4J_USERNAME and NEO4J_PASSWORD are required")
	}
	return nil
}

// GraphQuerier is the small persistence seam used by the Neo4j repositories.
// Keeping it narrower than the driver API lets repository tests use a fake
// without an Aura instance.
type GraphQuerier interface {
	Query(ctx context.Context, cypher string, params map[string]any) ([]map[string]any, error)
}

// Neo4jDB manages the Aura driver and database selection.
type Neo4jDB struct {
	driver   neo4j.DriverWithContext
	database string
}

// NewNeo4jDB connects to Aura and verifies connectivity before returning.
func NewNeo4jDB(ctx context.Context, cfg Neo4jConfig) (*Neo4jDB, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	driver, err := neo4j.NewDriverWithContext(
		cfg.URI,
		neo4j.BasicAuth(cfg.Username, cfg.Password, ""),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create Neo4j driver: %w", err)
	}

	checkCtx, cancel := context.WithTimeout(ctx, cfg.HealthCheckTimeout)
	defer cancel()
	if err := driver.VerifyConnectivity(checkCtx); err != nil {
		_ = driver.Close(checkCtx)
		return nil, fmt.Errorf("failed to connect to Neo4j: %w", err)
	}
	return &Neo4jDB{driver: driver, database: cfg.Database}, nil
}

// Query runs one Cypher statement and returns records as column maps. Write
// statements that return nothing produce an empty slice. Multi-statement
// strings are deliberately not supported by the driver.
func (d *Neo4jDB) Query(ctx context.Context, cypher string, params map[string]any) ([]map[string]any, error) {
	if d == nil || d.driver == nil {
		return nil, fmt.Errorf("Neo4j connection is not initialized")
	}
	session := d.driver.NewSession(ctx, neo4j.SessionConfig{
		DatabaseName: d.database,
		AccessMode:   neo4j.AccessModeWrite,
	})
	defer func() {
		_ = session.Close(ctx)
	}()

	result, err := session.Run(ctx, cypher, params)
	if err != nil {
		return nil, err
	}
	var records []map[string]any
	for result.Next(ctx) {
		records = append(records, result.Record().AsMap())
	}
	if err := result.Err(); err != nil {
		return nil, err
	}
	return records, nil
}

// VerifyConnectivity checks that Aura is reachable.
func (d *Neo4jDB) VerifyConnectivity(ctx context.Context) error {
	if d == nil || d.driver == nil {
		return fmt.Errorf("Neo4j connection is not initialized")
	}
	return d.driver.VerifyConnectivity(ctx)
}

// Close releases the driver.
func (d *Neo4jDB) Close(ctx context.Context) error {
	if d == nil || d.driver == nil {
		return nil
	}
	return d.driver.Close(ctx)
}
