package service

import (
	"context"
	"testing"
	"time"

	"neurfind/coordinator/config"
	"neurfind/coordinator/types"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewCoordinatorService(t *testing.T) {
	cfg := &config.Config{
		Environment: "test",
		DataNodes: config.DataNodeConfig{
			Endpoints: []string{"localhost:50051", "localhost:50052"},
			Timeout:   5,
		},
	}
	logger := logrus.New()

	service := NewCoordinatorService(cfg, logger)
	assert.NotNil(t, service)
	assert.Equal(t, cfg, service.config)
	assert.Equal(t, logger, service.logger)
	assert.NotNil(t, service.schemaMgr)
	assert.NotNil(t, service.router)
}

func TestCoordinatorService_EnsureIndex(t *testing.T) {
	cfg := &config.Config{Environment: "test"}
	logger := logrus.New()
	service := NewCoordinatorService(cfg, logger)

	// Test creating a new index
	err := service.EnsureIndex("test_index")
	assert.NoError(t, err)
	assert.True(t, service.schemaMgr.IndexExists("test_index"))

	// Test creating the same index again (should not fail)
	err = service.EnsureIndex("test_index")
	assert.NoError(t, err)
}

func TestCoordinatorService_IndexDocument(t *testing.T) {
	cfg := &config.Config{
		Environment: "test",
		DataNodes: config.DataNodeConfig{
			Endpoints: []string{"localhost:50051"},
			Timeout:   5,
		},
	}
	logger := logrus.New()
	service := NewCoordinatorService(cfg, logger)

	// Ensure index exists
	err := service.EnsureIndex("test_index")
	require.NoError(t, err)

	// Test indexing a document
	ctx := context.Background()
	document := map[string]interface{}{
		"title":   "Test Document",
		"content": "This is a test document",
		"tags":    []string{"test", "example"},
	}

	err = service.IndexDocument(ctx, "test_index", "doc1", document)
	assert.NoError(t, err)
}

func TestCoordinatorService_SearchDocuments(t *testing.T) {
	cfg := &config.Config{
		Environment: "test",
		DataNodes: config.DataNodeConfig{
			Endpoints: []string{"localhost:50051"},
			Timeout:   5,
		},
	}
	logger := logrus.New()
	service := NewCoordinatorService(cfg, logger)

	// Ensure index exists
	err := service.EnsureIndex("test_index")
	require.NoError(t, err)

	// Test searching documents
	ctx := context.Background()
	query := map[string]interface{}{
		"query": map[string]interface{}{
			"match": map[string]interface{}{
				"title": "test",
			},
		},
	}

	results, err := service.SearchDocuments(ctx, "test_index", query)
	assert.NoError(t, err)
	assert.NotNil(t, results)
}

func TestCoordinatorService_GetHealthyDataNodes(t *testing.T) {
	cfg := &config.Config{
		Environment: "test",
		DataNodes: config.DataNodeConfig{
			Endpoints: []string{"localhost:50051", "localhost:50052"},
			Timeout:   5,
		},
	}
	logger := logrus.New()
	service := NewCoordinatorService(cfg, logger)

	// Wait a bit for connections to be established
	time.Sleep(100 * time.Millisecond)

	healthyNodes := service.GetHealthyDataNodes()
	assert.Len(t, healthyNodes, 2)

	// Mark one node as unhealthy
	if len(healthyNodes) > 0 {
		healthyNodes[0].UpdateHealth(false)
	}

	healthyNodes = service.GetHealthyDataNodes()
	assert.Len(t, healthyNodes, 1)
}

func TestCoordinatorService_GetClusterHealth(t *testing.T) {
	cfg := &config.Config{
		Environment: "test",
		DataNodes: config.DataNodeConfig{
			Endpoints: []string{"localhost:50051"},
			Timeout:   5,
		},
	}
	logger := logrus.New()
	service := NewCoordinatorService(cfg, logger)

	health := service.GetClusterHealth()
	assert.NotNil(t, health)
	assert.Equal(t, "green", health["status"])
	assert.NotNil(t, health["nodes"])
}

func TestCoordinatorService_GetNodes(t *testing.T) {
	cfg := &config.Config{
		Environment: "test",
		DataNodes: config.DataNodeConfig{
			Endpoints: []string{"localhost:50051", "localhost:50052"},
			Timeout:   5,
		},
	}
	logger := logrus.New()
	service := NewCoordinatorService(cfg, logger)

	// Wait a bit for connections to be established
	time.Sleep(100 * time.Millisecond)

	nodes := service.GetNodes()
	assert.Len(t, nodes, 2)

	for _, node := range nodes {
		assert.NotEmpty(t, node["endpoint"])
		assert.NotNil(t, node["healthy"])
		assert.NotNil(t, node["last_seen"])
	}
}

func TestCoordinatorService_Close(t *testing.T) {
	cfg := &config.Config{
		Environment: "test",
		DataNodes: config.DataNodeConfig{
			Endpoints: []string{"localhost:50051"},
			Timeout:   5,
		},
	}
	logger := logrus.New()
	service := NewCoordinatorService(cfg, logger)

	// Wait a bit for connections to be established
	time.Sleep(100 * time.Millisecond)

	err := service.Close()
	assert.NoError(t, err)
}

func TestCoordinatorService_IndexDocument_NoHealthyNodes(t *testing.T) {
	cfg := &config.Config{
		Environment: "test",
		DataNodes: config.DataNodeConfig{
			Endpoints: []string{"invalid:9999"},
			Timeout:   1,
		},
	}
	logger := logrus.New()
	service := NewCoordinatorService(cfg, logger)

	// Ensure index exists
	err := service.EnsureIndex("test_index")
	require.NoError(t, err)

	// Test indexing with no healthy nodes
	ctx := context.Background()
	document := map[string]interface{}{
		"title": "Test Document",
	}

	err = service.IndexDocument(ctx, "test_index", "doc1", document)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "no healthy DataNode available")
}

func TestCoordinatorService_SearchDocuments_IndexNotExists(t *testing.T) {
	cfg := &config.Config{
		Environment: "test",
		DataNodes: config.DataNodeConfig{
			Endpoints: []string{"localhost:50051"},
			Timeout:   5,
		},
	}
	logger := logrus.New()
	service := NewCoordinatorService(cfg, logger)

	// Test searching on non-existent index
	ctx := context.Background()
	query := map[string]interface{}{
		"query": map[string]interface{}{
			"match": map[string]interface{}{
				"title": "test",
			},
		},
	}

	_, err := service.SearchDocuments(ctx, "non_existent_index", query)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "does not exist")
} 