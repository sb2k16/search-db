package executor

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"neurfind/coordinator/metadata"
	"neurfind/coordinator/query"
	"neurfind/coordinator/types"

	"github.com/sirupsen/logrus"
)

// SearchResult represents a search result from a DataNode
type SearchResult struct {
	ShardID     int                    `json:"shard_id"`
	NodeEndpoint string                `json:"node_endpoint"`
	Hits        []map[string]interface{} `json:"hits"`
	Total       int                    `json:"total"`
	MaxScore    float64                `json:"max_score"`
	Took        int64                  `json:"took"`
	Error       error                  `json:"error,omitempty"`
}

// AggregatedResult represents the final aggregated search result
type AggregatedResult struct {
	Took     int64                    `json:"took"`
	TimedOut bool                     `json:"timed_out"`
	Shards   map[string]interface{}   `json:"_shards"`
	Hits     HitsResult               `json:"hits"`
	Aggs     map[string]interface{}   `json:"aggregations,omitempty"`
}

// HitsResult represents the hits section of search results
type HitsResult struct {
	Total    TotalHits                `json:"total"`
	MaxScore float64                  `json:"max_score"`
	Hits     []map[string]interface{} `json:"hits"`
}

// TotalHits represents total hits information
type TotalHits struct {
	Value    int    `json:"value"`
	Relation string `json:"relation"`
}

// Executor handles query execution with fanout and result aggregation
type Executor struct {
	metadataManager *metadata.Manager
	dataNodes       map[string]*types.DataNodeClient
	logger          *logrus.Logger
}

// NewExecutor creates a new query executor
func NewExecutor(metadataManager *metadata.Manager, dataNodes map[string]*types.DataNodeClient, logger *logrus.Logger) *Executor {
	return &Executor{
		metadataManager: metadataManager,
		dataNodes:       dataNodes,
		logger:          logger,
	}
}

// ExecuteSearch executes a search query with fanout to appropriate shards
func (e *Executor) ExecuteSearch(ctx context.Context, parsedQuery *query.Query) (*AggregatedResult, error) {
	startTime := time.Now()

	// Get shards for the query
	shards, err := e.metadataManager.GetShardsForQuery(parsedQuery.IndexName, parsedQuery.RoutingKey)
	if err != nil {
		return nil, fmt.Errorf("failed to get shards for query: %w", err)
	}

	if len(shards) == 0 {
		// No shards found, return empty result
		return e.createEmptyResult(), nil
	}

	// Execute query on each shard concurrently
	results := e.executeOnShards(ctx, parsedQuery, shards)

	// Aggregate results
	aggregatedResult := e.aggregateResults(results, parsedQuery, startTime)

	return aggregatedResult, nil
}

// executeOnShards executes the query on multiple shards concurrently
func (e *Executor) executeOnShards(ctx context.Context, parsedQuery *query.Query, shards []*metadata.ShardInfo) []*SearchResult {
	var wg sync.WaitGroup
	results := make([]*SearchResult, len(shards))
	
	// Set timeout for the entire operation
	timeout := parsedQuery.Timeout
	if timeout == 0 {
		timeout = 30 * time.Second // Default timeout
	}
	
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Execute on each shard in a goroutine
	for i, shard := range shards {
		wg.Add(1)
		go func(index int, shardInfo *metadata.ShardInfo) {
			defer wg.Done()
			results[index] = e.executeOnShard(ctx, parsedQuery, shardInfo)
		}(i, shard)
	}

	// Wait for all goroutines to complete or timeout
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		// All goroutines completed
	case <-ctx.Done():
		// Timeout or cancellation
		e.logger.WithError(ctx.Err()).Warn("Query execution timed out or was cancelled")
	}

	return results
}

// executeOnShard executes the query on a single shard
func (e *Executor) executeOnShard(ctx context.Context, parsedQuery *query.Query, shard *metadata.ShardInfo) *SearchResult {
	result := &SearchResult{
		ShardID:     shard.ShardID,
		NodeEndpoint: shard.PrimaryNode,
		Hits:        []map[string]interface{}{},
		Total:       0,
		MaxScore:    0.0,
		Took:        0,
	}

	// Check if the primary node is available
	dataNode, exists := e.dataNodes[shard.PrimaryNode]
	if !exists || !dataNode.Healthy {
		result.Error = fmt.Errorf("primary node %s is not available", shard.PrimaryNode)
		return result
	}

	// TODO: Implement actual gRPC call to DataNode
	// For now, return mock result
	result.Hits = []map[string]interface{}{
		{
			"_index": parsedQuery.IndexName,
			"_id":    fmt.Sprintf("doc_%d", shard.ShardID),
			"_score": 1.0,
			"_source": map[string]interface{}{
				"title":   fmt.Sprintf("Document from shard %d", shard.ShardID),
				"content": "Sample content",
			},
		},
	}
	result.Total = 1
	result.MaxScore = 1.0
	result.Took = 5 // Mock response time

	e.logger.WithFields(logrus.Fields{
		"shard_id": shard.ShardID,
		"node":     shard.PrimaryNode,
		"hits":     result.Total,
		"took":     result.Took,
	}).Debug("Executed query on shard")

	return result
}

// aggregateResults aggregates results from multiple shards
func (e *Executor) aggregateResults(results []*SearchResult, parsedQuery *query.Query, startTime time.Time) *AggregatedResult {
	// Count successful and failed shards
	successful := 0
	failed := 0
	var allHits []map[string]interface{}
	var maxScore float64
	var totalHits int

	// Collect hits from all shards
	for _, result := range results {
		if result.Error != nil {
			failed++
			e.logger.WithError(result.Error).WithField("shard_id", result.ShardID).Warn("Shard query failed")
			continue
		}

		successful++
		totalHits += result.Total
		allHits = append(allHits, result.Hits...)

		if result.MaxScore > maxScore {
			maxScore = result.MaxScore
		}
	}

	// Sort hits by score (descending)
	sort.Slice(allHits, func(i, j int) bool {
		scoreI, _ := allHits[i]["_score"].(float64)
		scoreJ, _ := allHits[j]["_score"].(float64)
		return scoreI > scoreJ
	})

	// Apply pagination
	from := parsedQuery.Pagination.From
	size := parsedQuery.Pagination.Size
	end := from + size

	if end > len(allHits) {
		end = len(allHits)
	}

	if from >= len(allHits) {
		from = len(allHits)
	}

	paginatedHits := allHits[from:end]

	// Calculate total time
	totalTime := time.Since(startTime).Milliseconds()

	// Create shards info
	shardsInfo := map[string]interface{}{
		"total":      len(results),
		"successful": successful,
		"skipped":    0,
		"failed":     failed,
	}

	// Create hits result
	hitsResult := HitsResult{
		Total: TotalHits{
			Value:    totalHits,
			Relation: "eq",
		},
		MaxScore: maxScore,
		Hits:     paginatedHits,
	}

	// Create aggregated result
	aggregatedResult := &AggregatedResult{
		Took:     totalTime,
		TimedOut: false, // TODO: Implement timeout detection
		Shards:   shardsInfo,
		Hits:     hitsResult,
	}

	// TODO: Handle aggregations if present
	if parsedQuery.Aggregations != nil {
		aggregatedResult.Aggs = make(map[string]interface{})
		// Implement aggregation logic
	}

	e.logger.WithFields(logrus.Fields{
		"total_shards": len(results),
		"successful":   successful,
		"failed":       failed,
		"total_hits":   totalHits,
		"returned":     len(paginatedHits),
		"took":         totalTime,
	}).Info("Aggregated search results")

	return aggregatedResult
}

// createEmptyResult creates an empty search result
func (e *Executor) createEmptyResult() *AggregatedResult {
	return &AggregatedResult{
		Took:     0,
		TimedOut: false,
		Shards: map[string]interface{}{
			"total":      0,
			"successful": 0,
			"skipped":    0,
			"failed":     0,
		},
		Hits: HitsResult{
			Total: TotalHits{
				Value:    0,
				Relation: "eq",
			},
			MaxScore: 0.0,
			Hits:     []map[string]interface{}{},
		},
	}
}

// ExecuteIndex executes an index operation
func (e *Executor) ExecuteIndex(ctx context.Context, indexName string, documentID string, document map[string]interface{}) error {
	// Determine which shard should handle this document
	shards, err := e.metadataManager.GetShardsForQuery(indexName, documentID)
	if err != nil {
		return fmt.Errorf("failed to get shard for document: %w", err)
	}

	if len(shards) == 0 {
		return fmt.Errorf("no shards available for index %s", indexName)
	}

	// Use the first shard (should be the only one for routed queries)
	shard := shards[0]

	// Check if the primary node is available
	dataNode, exists := e.dataNodes[shard.PrimaryNode]
	if !exists || !dataNode.Healthy {
		return fmt.Errorf("primary node %s is not available", shard.PrimaryNode)
	}

	// TODO: Implement actual gRPC call to DataNode
	e.logger.WithFields(logrus.Fields{
		"index":      indexName,
		"document_id": documentID,
		"shard_id":   shard.ShardID,
		"node":       shard.PrimaryNode,
	}).Info("Indexed document")

	return nil
}

// ExecuteBulkIndex executes bulk indexing operations
func (e *Executor) ExecuteBulkIndex(ctx context.Context, operations []map[string]interface{}) error {
	// Group operations by shard
	operationsByShard := make(map[string][]map[string]interface{})

	for _, op := range operations {
		indexName, ok := op["index"].(string)
		if !ok {
			return fmt.Errorf("invalid operation: missing index name")
		}

		documentID, ok := op["id"].(string)
		if !ok {
			documentID = "auto-generated" // TODO: Generate ID
		}

		// Determine shard for this operation
		shards, err := e.metadataManager.GetShardsForQuery(indexName, documentID)
		if err != nil {
			return fmt.Errorf("failed to get shard for operation: %w", err)
		}

		if len(shards) == 0 {
			return fmt.Errorf("no shards available for index %s", indexName)
		}

		shard := shards[0]
		shardKey := fmt.Sprintf("%s:%d", shard.PrimaryNode, shard.ShardID)
		operationsByShard[shardKey] = append(operationsByShard[shardKey], op)
	}

	// Execute bulk operations on each shard concurrently
	var wg sync.WaitGroup
	errors := make(chan error, len(operationsByShard))

	for shardKey, ops := range operationsByShard {
		wg.Add(1)
		go func(key string, operations []map[string]interface{}) {
			defer wg.Done()
			if err := e.executeBulkOnShard(ctx, operations); err != nil {
				errors <- fmt.Errorf("bulk operation failed on shard %s: %w", key, err)
			}
		}(shardKey, ops)
	}

	// Wait for all goroutines to complete
	wg.Wait()
	close(errors)

	// Check for errors
	for err := range errors {
		e.logger.WithError(err).Error("Bulk operation error")
		return err
	}

	e.logger.WithField("total_operations", len(operations)).Info("Completed bulk indexing")
	return nil
}

// executeBulkOnShard executes bulk operations on a single shard
func (e *Executor) executeBulkOnShard(ctx context.Context, operations []map[string]interface{}) error {
	// TODO: Implement actual bulk gRPC call to DataNode
	// For now, just log the operation
	e.logger.WithField("operations", len(operations)).Debug("Executed bulk operations on shard")
	return nil
} 