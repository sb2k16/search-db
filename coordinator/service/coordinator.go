package service

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"neurfind/coordinator/config"
	"neurfind/coordinator/schema"
	"neurfind/coordinator/routing"
	"neurfind/coordinator/types"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// CoordinatorService handles the main business logic for the Coordinator
type CoordinatorService struct {
	config     *config.Config
	logger     *logrus.Logger
	schemaMgr  *schema.Manager
	router     *routing.Router
	dataNodes  map[string]*types.DataNodeClient
	mu         sync.RWMutex
}

// NewCoordinatorService creates a new CoordinatorService instance
func NewCoordinatorService(cfg *config.Config, logger *logrus.Logger) *CoordinatorService {
	service := &CoordinatorService{
		config:    cfg,
		logger:    logger,
		schemaMgr: schema.NewManager(logger),
		router:    routing.NewRouter(logger),
		dataNodes: make(map[string]*types.DataNodeClient),
	}

	// Initialize DataNode connections
	service.initializeDataNodes()

	return service
}

// initializeDataNodes establishes connections to DataNodes
func (s *CoordinatorService) initializeDataNodes() {
	endpoints := s.config.GetDataNodeEndpoints()
	
	for _, endpoint := range endpoints {
		s.connectToDataNode(endpoint)
	}

	s.logger.WithField("count", len(s.dataNodes)).Info("Initialized DataNode connections")
}

// connectToDataNode establishes a connection to a DataNode
func (s *CoordinatorService) connectToDataNode(endpoint string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Check if already connected
	if _, exists := s.dataNodes[endpoint]; exists {
		return
	}

	// Create DataNode client
	client, err := types.NewDataNodeClient(endpoint)
	if err != nil {
		s.logger.WithError(err).WithField("endpoint", endpoint).Error("Failed to create DataNode client")
		return
	}

	s.dataNodes[endpoint] = client
	s.logger.WithField("endpoint", endpoint).Info("Connected to DataNode")

	// Start health check goroutine
	go s.healthCheckDataNode(client)
}

// healthCheckDataNode periodically checks the health of a DataNode
func (s *CoordinatorService) healthCheckDataNode(client *types.DataNodeClient) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			healthy := s.checkDataNodeHealth(client)
			
			s.mu.Lock()
			client.Healthy = healthy
			if healthy {
				client.LastSeen = time.Now()
			}
			s.mu.Unlock()

			if !healthy {
				s.logger.WithField("endpoint", client.Endpoint).Warn("DataNode health check failed")
			}
		}
	}
}

// checkDataNodeHealth checks if a DataNode is healthy
func (s *CoordinatorService) checkDataNodeHealth(client *types.DataNodeClient) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	req := &types.HealthRequest{Detailed: false}
	_, err := client.client.Health(ctx, req)
	
	healthy := err == nil
	client.UpdateHealth(healthy)
	return healthy
}

// GetHealthyDataNodes returns a list of healthy DataNodes
func (s *CoordinatorService) GetHealthyDataNodes() []*types.DataNodeClient {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var healthy []*types.DataNodeClient
	for _, client := range s.dataNodes {
		if client.Healthy {
			healthy = append(healthy, client)
		}
	}

	return healthy
}

// IndexDocument indexes a document in the specified index
func (s *CoordinatorService) IndexDocument(ctx context.Context, indexName string, documentID string, document map[string]interface{}) error {
	s.logger.WithFields(logrus.Fields{
		"index":      indexName,
		"document_id": documentID,
	}).Debug("Indexing document")

	// Validate index exists or create it
	if err := s.schemaMgr.EnsureIndex(indexName); err != nil {
		return fmt.Errorf("failed to ensure index: %w", err)
	}

	// Route document to appropriate DataNode
	dataNode := s.router.SelectDataNode(indexName, documentID, s.GetHealthyDataNodes())
	if dataNode == nil {
		return fmt.Errorf("no healthy DataNode available")
	}

	// Convert document to proto format
	doc := types.MapToDocument(documentID, document)
	
	// Create index request
	req := &types.IndexRequest{
		IndexName: indexName,
		Document:  doc,
		Upsert:    true,
	}

	// Send request to DataNode
	resp, err := dataNode.client.Index(ctx, req)
	if err != nil {
		return fmt.Errorf("failed to index document on DataNode %s: %w", dataNode.Endpoint, err)
	}

	if resp.Error != nil {
		return fmt.Errorf("DataNode error: %s", resp.Error.Message)
	}

	s.logger.WithFields(logrus.Fields{
		"index":      indexName,
		"document_id": documentID,
		"datanode":   dataNode.Endpoint,
		"result":     resp.Result,
	}).Info("Document indexed successfully")

	return nil
}

// SearchDocuments searches for documents in the specified index
func (s *CoordinatorService) SearchDocuments(ctx context.Context, indexName string, query map[string]interface{}) ([]map[string]interface{}, error) {
	s.logger.WithFields(logrus.Fields{
		"index": indexName,
		"query": query,
	}).Debug("Searching documents")

	// Validate index exists
	if !s.schemaMgr.IndexExists(indexName) {
		return nil, fmt.Errorf("index %s does not exist", indexName)
	}

	// Get all healthy DataNodes for distributed search
	dataNodes := s.GetHealthyDataNodes()
	if len(dataNodes) == 0 {
		return nil, fmt.Errorf("no healthy DataNode available")
	}

	// Serialize query (simplified - in real implementation would use proper query DSL)
	queryBytes, err := json.Marshal(query)
	if err != nil {
		return nil, fmt.Errorf("failed to serialize query: %w", err)
	}

	// Create search request
	req := &types.SearchRequest{
		IndexName: indexName,
		Query:     queryBytes,
		Size:      10,
		From:      0,
		Context:   make(map[string]string),
	}

	// Execute search on all DataNodes and aggregate results
	var allResults []map[string]interface{}
	var maxScore float32

	for _, dataNode := range dataNodes {
		resp, err := dataNode.client.Search(ctx, req)
		if err != nil {
			s.logger.WithError(err).WithField("datanode", dataNode.Endpoint).Warn("Search failed on DataNode")
			continue
		}

		if resp.Error != nil {
			s.logger.WithField("datanode", dataNode.Endpoint).WithField("error", resp.Error.Message).Warn("DataNode search error")
			continue
		}

		// Convert results to map format
		for _, result := range resp.Results {
			if result.Document != nil {
				docMap := types.DocumentToMap(result.Document)
				docMap["_score"] = result.Score
				allResults = append(allResults, docMap)
			}
		}

		if resp.MaxScore > maxScore {
			maxScore = resp.MaxScore
		}
	}

	s.logger.WithFields(logrus.Fields{
		"index":     indexName,
		"results":   len(allResults),
		"max_score": maxScore,
	}).Info("Search completed")

	return allResults, nil
}

// GetDocument retrieves a document by ID
func (s *CoordinatorService) GetDocument(ctx context.Context, indexName string, documentID string) (map[string]interface{}, error) {
	s.logger.WithFields(logrus.Fields{
		"index":      indexName,
		"document_id": documentID,
	}).Debug("Getting document")

	// Validate index exists
	if !s.schemaMgr.IndexExists(indexName) {
		return nil, fmt.Errorf("index %s does not exist", indexName)
	}

	// Route to appropriate DataNode
	dataNode := s.router.SelectDataNode(indexName, documentID, s.GetHealthyDataNodes())
	if dataNode == nil {
		return nil, fmt.Errorf("no healthy DataNode available")
	}

	// TODO: Implement actual document retrieval when gRPC proto is available
	s.logger.WithFields(logrus.Fields{
		"index":      indexName,
		"document_id": documentID,
		"datanode":   dataNode.Endpoint,
	}).Info("Document retrieval routed to DataNode")

	return nil, fmt.Errorf("document not found")
}

// DeleteDocument deletes a document by ID
func (s *CoordinatorService) DeleteDocument(ctx context.Context, indexName string, documentID string) error {
	s.logger.WithFields(logrus.Fields{
		"index":      indexName,
		"document_id": documentID,
	}).Debug("Deleting document")

	// Validate index exists
	if !s.schemaMgr.IndexExists(indexName) {
		return fmt.Errorf("index %s does not exist", indexName)
	}

	// Route to appropriate DataNode
	dataNode := s.router.SelectDataNode(indexName, documentID, s.GetHealthyDataNodes())
	if dataNode == nil {
		return fmt.Errorf("no healthy DataNode available")
	}

	// TODO: Implement actual document deletion when gRPC proto is available
	s.logger.WithFields(logrus.Fields{
		"index":      indexName,
		"document_id": documentID,
		"datanode":   dataNode.Endpoint,
	}).Info("Document deletion routed to DataNode")

	return nil
}

// BulkIndex performs bulk indexing operations
func (s *CoordinatorService) BulkIndex(ctx context.Context, operations []map[string]interface{}) error {
	s.logger.WithField("count", len(operations)).Debug("Performing bulk index")

	// Group operations by index and DataNode
	operationsByDataNode := make(map[string][]map[string]interface{})

	for _, op := range operations {
		// Extract operation details
		indexName, ok := op["index"].(string)
		if !ok {
			return fmt.Errorf("invalid operation: missing index name")
		}

		documentID, ok := op["id"].(string)
		if !ok {
			documentID = uuid.New().String() // Generate ID if not provided
		}

		// Route to appropriate DataNode
		dataNode := s.router.SelectDataNode(indexName, documentID, s.GetHealthyDataNodes())
		if dataNode == nil {
			return fmt.Errorf("no healthy DataNode available")
		}

		// Group by DataNode endpoint
		operationsByDataNode[dataNode.Endpoint] = append(operationsByDataNode[dataNode.Endpoint], op)
	}

	// TODO: Implement actual bulk indexing when gRPC proto is available
	s.logger.WithField("datanodes", len(operationsByDataNode)).Info("Bulk index operations grouped by DataNode")

	return nil
}

// EnsureIndex ensures an index exists, creating it if necessary
func (s *CoordinatorService) EnsureIndex(indexName string) error {
	return s.schemaMgr.EnsureIndex(indexName)
}

// GetSchema returns the schema for an index
func (s *CoordinatorService) GetSchema(indexName string) (map[string]interface{}, error) {
	return s.schemaMgr.GetSchema(indexName)
}

// UpdateSchema updates the schema for an index
func (s *CoordinatorService) UpdateSchema(indexName string, schema map[string]interface{}) error {
	return s.schemaMgr.UpdateSchema(indexName, schema)
}

// GetClusterHealth returns the health status of the cluster
func (s *CoordinatorService) GetClusterHealth() map[string]interface{} {
	s.mu.RLock()
	defer s.mu.RUnlock()

	healthyCount := 0
	totalCount := len(s.dataNodes)

	for _, client := range s.dataNodes {
		if client.Healthy {
			healthyCount++
		}
	}

	status := "green"
	if healthyCount == 0 {
		status = "red"
	} else if healthyCount < totalCount {
		status = "yellow"
	}

	return map[string]interface{}{
		"status":        status,
		"healthy_nodes": healthyCount,
		"total_nodes":   totalCount,
		"timestamp":     time.Now().Unix(),
	}
}

// GetNodes returns information about all nodes in the cluster
func (s *CoordinatorService) GetNodes() []map[string]interface{} {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var nodes []map[string]interface{}
	for endpoint, client := range s.dataNodes {
		node := map[string]interface{}{
			"endpoint":  endpoint,
			"healthy":   client.Healthy,
			"last_seen": client.LastSeen.Unix(),
			"type":      "datanode",
		}
		nodes = append(nodes, node)
	}

	return nodes
}

// Close closes all DataNode connections
func (s *CoordinatorService) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	for endpoint, client := range s.dataNodes {
		if err := client.Conn.Close(); err != nil {
			s.logger.WithError(err).WithField("endpoint", endpoint).Error("Failed to close DataNode connection")
		}
	}

	s.logger.Info("Closed all DataNode connections")
	return nil
} 