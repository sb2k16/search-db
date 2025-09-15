package routing

import (
	"fmt"
	"hash/fnv"
	"sort"
	"time"

	"neurfind/coordinator/types"

	"github.com/sirupsen/logrus"
)

// Router handles document and query routing to DataNodes
type Router struct {
	logger *logrus.Logger
}

// RoutingStrategy defines how documents are routed to DataNodes
type RoutingStrategy string

const (
	StrategyHash     RoutingStrategy = "hash"
	StrategyRoundRobin RoutingStrategy = "round_robin"
	StrategyRandom   RoutingStrategy = "random"
)

// NewRouter creates a new router instance
func NewRouter(logger *logrus.Logger) *Router {
	return &Router{
		logger: logger,
	}
}

// SelectDataNode selects a DataNode for a document based on routing strategy
func (r *Router) SelectDataNode(indexName string, documentID string, dataNodes []*types.DataNodeClient) *types.DataNodeClient {
	if len(dataNodes) == 0 {
		return nil
	}

	if len(dataNodes) == 1 {
		return dataNodes[0]
	}

	// Use hash-based routing by default
	return r.hashBasedRouting(indexName, documentID, dataNodes)
}

// hashBasedRouting routes documents based on hash of index name and document ID
func (r *Router) hashBasedRouting(indexName string, documentID string, dataNodes []*types.DataNodeClient) *types.DataNodeClient {
	// Create a consistent hash key
	hashKey := fmt.Sprintf("%s:%s", indexName, documentID)
	
	// Use FNV-1a hash for better distribution
	h := fnv.New32a()
	h.Write([]byte(hashKey))
	hashValue := h.Sum32()
	
	// Select DataNode based on hash
	nodeIndex := int(hashValue) % len(dataNodes)
	
	r.logger.WithFields(logrus.Fields{
		"index":      indexName,
		"document_id": documentID,
		"hash_key":   hashKey,
		"hash_value": hashValue,
		"node_index": nodeIndex,
		"datanode":   dataNodes[nodeIndex].Endpoint,
	}).Debug("Hash-based routing selected DataNode")
	
	return dataNodes[nodeIndex]
}

// roundRobinRouting routes documents in round-robin fashion
func (r *Router) roundRobinRouting(dataNodes []*types.DataNodeClient) *types.DataNodeClient {
	// TODO: Implement round-robin with atomic counter
	// For now, use simple modulo on current time
	nodeIndex := int(time.Now().UnixNano()) % len(dataNodes)
	return dataNodes[nodeIndex]
}

// randomRouting routes documents randomly
func (r *Router) randomRouting(dataNodes []*types.DataNodeClient) *types.DataNodeClient {
	// TODO: Implement proper random selection
	// For now, use simple modulo on current time
	nodeIndex := int(time.Now().UnixNano()) % len(dataNodes)
	return dataNodes[nodeIndex]
}

// SelectDataNodesForSearch selects DataNodes for distributed search
func (r *Router) SelectDataNodesForSearch(indexName string, query map[string]interface{}, dataNodes []*types.DataNodeClient) []*types.DataNodeClient {
	if len(dataNodes) == 0 {
		return nil
	}

	// For search operations, we typically want to query all DataNodes
	// unless the query specifies routing
	if routing := r.extractRoutingFromQuery(query); routing != "" {
		// Route to specific DataNode based on routing value
		return r.selectDataNodesByRouting(indexName, routing, dataNodes)
	}

	// Return all healthy DataNodes for distributed search
	r.logger.WithFields(logrus.Fields{
		"index":     indexName,
		"datanodes": len(dataNodes),
	}).Debug("Distributed search across all DataNodes")

	return dataNodes
}

// extractRoutingFromQuery extracts routing information from search query
func (r *Router) extractRoutingFromQuery(query map[string]interface{}) string {
	// Check for routing in query
	if routing, ok := query["routing"].(string); ok {
		return routing
	}

	// Check for routing in query body
	if queryBody, ok := query["query"].(map[string]interface{}); ok {
		if routing, ok := queryBody["routing"].(string); ok {
			return routing
		}
	}

	return ""
}

// selectDataNodesByRouting selects DataNodes based on routing value
func (r *Router) selectDataNodesByRouting(indexName string, routing string, dataNodes []*types.DataNodeClient) []*types.DataNodeClient {
	if len(dataNodes) == 0 {
		return nil
	}

	// Use hash-based routing to select DataNode
	hashKey := fmt.Sprintf("%s:%s", indexName, routing)
	h := fnv.New32a()
	h.Write([]byte(hashKey))
	hashValue := h.Sum32()
	
	nodeIndex := int(hashValue) % len(dataNodes)
	selectedNode := dataNodes[nodeIndex]

	r.logger.WithFields(logrus.Fields{
		"index":      indexName,
		"routing":    routing,
		"hash_key":   hashKey,
		"hash_value": hashValue,
		"node_index": nodeIndex,
		"datanode":   selectedNode.Endpoint,
	}).Debug("Routing-based search selected DataNode")

	return []*types.DataNodeClient{selectedNode}
}

// GetShardDistribution returns the distribution of shards across DataNodes
func (r *Router) GetShardDistribution(indexName string, numShards int, dataNodes []*types.DataNodeClient) map[string][]int {
	if len(dataNodes) == 0 || numShards <= 0 {
		return make(map[string][]int)
	}

	distribution := make(map[string][]int)
	
	// Distribute shards across DataNodes
	for shardID := 0; shardID < numShards; shardID++ {
		// Use hash-based routing for shard distribution
		hashKey := fmt.Sprintf("%s:shard:%d", indexName, shardID)
		h := fnv.New32a()
		h.Write([]byte(hashKey))
		hashValue := h.Sum32()
		
		nodeIndex := int(hashValue) % len(dataNodes)
		dataNode := dataNodes[nodeIndex]
		
		distribution[dataNode.Endpoint] = append(distribution[dataNode.Endpoint], shardID)
	}

	r.logger.WithFields(logrus.Fields{
		"index":        indexName,
		"num_shards":   numShards,
		"datanodes":    len(dataNodes),
		"distribution": distribution,
	}).Debug("Shard distribution calculated")

	return distribution
}

// GetShardForDocument returns the shard ID for a document
func (r *Router) GetShardForDocument(indexName string, documentID string, numShards int) int {
	if numShards <= 0 {
		return 0
	}

	// Use hash-based routing to determine shard
	hashKey := fmt.Sprintf("%s:%s", indexName, documentID)
	h := fnv.New32a()
	h.Write([]byte(hashKey))
	hashValue := h.Sum32()
	
	shardID := int(hashValue) % numShards

	r.logger.WithFields(logrus.Fields{
		"index":      indexName,
		"document_id": documentID,
		"hash_key":   hashKey,
		"hash_value": hashValue,
		"shard_id":   shardID,
		"num_shards": numShards,
	}).Debug("Shard ID calculated for document")

	return shardID
}

// GetDataNodeForShard returns the DataNode responsible for a specific shard
func (r *Router) GetDataNodeForShard(indexName string, shardID int, dataNodes []*types.DataNodeClient) *types.DataNodeClient {
	if len(dataNodes) == 0 {
		return nil
	}

	// Use hash-based routing to determine DataNode for shard
	hashKey := fmt.Sprintf("%s:shard:%d", indexName, shardID)
	h := fnv.New32a()
	h.Write([]byte(hashKey))
	hashValue := h.Sum32()
	
	nodeIndex := int(hashValue) % len(dataNodes)
	selectedNode := dataNodes[nodeIndex]

	r.logger.WithFields(logrus.Fields{
		"index":      indexName,
		"shard_id":   shardID,
		"hash_key":   hashKey,
		"hash_value": hashValue,
		"node_index": nodeIndex,
		"datanode":   selectedNode.Endpoint,
	}).Debug("DataNode selected for shard")

	return selectedNode
}

// LoadBalance distributes load across DataNodes
func (r *Router) LoadBalance(dataNodes []*types.DataNodeClient) []*types.DataNodeClient {
	if len(dataNodes) == 0 {
		return nil
	}

	// Sort DataNodes by load (for now, just return as-is)
	// TODO: Implement actual load balancing based on metrics
	sortedNodes := make([]*types.DataNodeClient, len(dataNodes))
	copy(sortedNodes, dataNodes)

	// Sort by endpoint for consistent ordering
	sort.Slice(sortedNodes, func(i, j int) bool {
		return sortedNodes[i].Endpoint < sortedNodes[j].Endpoint
	})

	return sortedNodes
}

// ValidateRouting validates routing configuration
func (r *Router) ValidateRouting(strategy RoutingStrategy) error {
	validStrategies := []RoutingStrategy{
		StrategyHash,
		StrategyRoundRobin,
		StrategyRandom,
	}

	for _, validStrategy := range validStrategies {
		if strategy == validStrategy {
			return nil
		}
	}

	return fmt.Errorf("invalid routing strategy: %s", strategy)
} 