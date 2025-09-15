package metadata

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/sirupsen/logrus"
)

// ShardInfo represents information about a shard
type ShardInfo struct {
	IndexName    string            `json:"index_name"`
	ShardID      int               `json:"shard_id"`
	PrimaryNode  string            `json:"primary_node"`
	ReplicaNodes []string          `json:"replica_nodes"`
	State        ShardState        `json:"state"`
	Metadata     map[string]string `json:"metadata,omitempty"`
	CreatedAt    time.Time         `json:"created_at"`
	UpdatedAt    time.Time         `json:"updated_at"`
}

// ShardState represents the state of a shard
type ShardState string

const (
	ShardStateActive   ShardState = "active"
	ShardStateInactive ShardState = "inactive"
	ShardStateRelocating ShardState = "relocating"
	ShardStateInitializing ShardState = "initializing"
)

// NodeInfo represents information about a DataNode
type NodeInfo struct {
	Endpoint     string            `json:"endpoint"`
	State        NodeState         `json:"state"`
	Shards       []int             `json:"shards"`
	Capabilities map[string]string `json:"capabilities,omitempty"`
	LastSeen     time.Time         `json:"last_seen"`
	CreatedAt    time.Time         `json:"created_at"`
	UpdatedAt    time.Time         `json:"updated_at"`
}

// NodeState represents the state of a DataNode
type NodeState string

const (
	NodeStateActive   NodeState = "active"
	NodeStateInactive NodeState = "inactive"
	NodeStateJoining  NodeState = "joining"
	NodeStateLeaving  NodeState = "leaving"
)

// Store defines the interface for metadata storage
type Store interface {
	// Shard operations
	GetShard(indexName string, shardID int) (*ShardInfo, error)
	GetShardsForIndex(indexName string) ([]*ShardInfo, error)
	CreateShard(shard *ShardInfo) error
	UpdateShard(shard *ShardInfo) error
	DeleteShard(indexName string, shardID int) error

	// Node operations
	GetNode(endpoint string) (*NodeInfo, error)
	GetAllNodes() ([]*NodeInfo, error)
	CreateNode(node *NodeInfo) error
	UpdateNode(node *NodeInfo) error
	DeleteNode(endpoint string) error

	// Index operations
	GetIndexShards(indexName string) ([]*ShardInfo, error)
	GetShardDistribution(indexName string) (map[string][]int, error)

	// Health and maintenance
	Health() error
	Close() error
}

// InMemoryStore is a simple in-memory implementation of the metadata store
type InMemoryStore struct {
	shards map[string]*ShardInfo // key: "index:shardID"
	nodes  map[string]*NodeInfo  // key: endpoint
	mu     sync.RWMutex
	logger *logrus.Logger
}

// NewInMemoryStore creates a new in-memory metadata store
func NewInMemoryStore(logger *logrus.Logger) *InMemoryStore {
	return &InMemoryStore{
		shards: make(map[string]*ShardInfo),
		nodes:  make(map[string]*NodeInfo),
		logger: logger,
	}
}

// GetShard retrieves a shard by index name and shard ID
func (s *InMemoryStore) GetShard(indexName string, shardID int) (*ShardInfo, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	key := fmt.Sprintf("%s:%d", indexName, shardID)
	shard, exists := s.shards[key]
	if !exists {
		return nil, fmt.Errorf("shard %s not found", key)
	}

	return shard, nil
}

// GetShardsForIndex retrieves all shards for an index
func (s *InMemoryStore) GetShardsForIndex(indexName string) ([]*ShardInfo, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var shards []*ShardInfo
	for key, shard := range s.shards {
		if shard.IndexName == indexName {
			shards = append(shards, shard)
		}
	}

	return shards, nil
}

// CreateShard creates a new shard
func (s *InMemoryStore) CreateShard(shard *ShardInfo) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	key := fmt.Sprintf("%s:%d", shard.IndexName, shard.ShardID)
	if _, exists := s.shards[key]; exists {
		return fmt.Errorf("shard %s already exists", key)
	}

	shard.CreatedAt = time.Now()
	shard.UpdatedAt = time.Now()
	s.shards[key] = shard

	s.logger.WithFields(logrus.Fields{
		"index":   shard.IndexName,
		"shard_id": shard.ShardID,
		"primary": shard.PrimaryNode,
	}).Info("Created shard")

	return nil
}

// UpdateShard updates an existing shard
func (s *InMemoryStore) UpdateShard(shard *ShardInfo) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	key := fmt.Sprintf("%s:%d", shard.IndexName, shard.ShardID)
	if _, exists := s.shards[key]; !exists {
		return fmt.Errorf("shard %s not found", key)
	}

	shard.UpdatedAt = time.Now()
	s.shards[key] = shard

	s.logger.WithFields(logrus.Fields{
		"index":   shard.IndexName,
		"shard_id": shard.ShardID,
		"state":   shard.State,
	}).Info("Updated shard")

	return nil
}

// DeleteShard deletes a shard
func (s *InMemoryStore) DeleteShard(indexName string, shardID int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	key := fmt.Sprintf("%s:%d", indexName, shardID)
	if _, exists := s.shards[key]; !exists {
		return fmt.Errorf("shard %s not found", key)
	}

	delete(s.shards, key)

	s.logger.WithFields(logrus.Fields{
		"index":   indexName,
		"shard_id": shardID,
	}).Info("Deleted shard")

	return nil
}

// GetNode retrieves a node by endpoint
func (s *InMemoryStore) GetNode(endpoint string) (*NodeInfo, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	node, exists := s.nodes[endpoint]
	if !exists {
		return nil, fmt.Errorf("node %s not found", endpoint)
	}

	return node, nil
}

// GetAllNodes retrieves all nodes
func (s *InMemoryStore) GetAllNodes() ([]*NodeInfo, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var nodes []*NodeInfo
	for _, node := range s.nodes {
		nodes = append(nodes, node)
	}

	return nodes, nil
}

// CreateNode creates a new node
func (s *InMemoryStore) CreateNode(node *NodeInfo) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.nodes[node.Endpoint]; exists {
		return fmt.Errorf("node %s already exists", node.Endpoint)
	}

	node.CreatedAt = time.Now()
	node.UpdatedAt = time.Now()
	s.nodes[node.Endpoint] = node

	s.logger.WithField("endpoint", node.Endpoint).Info("Created node")

	return nil
}

// UpdateNode updates an existing node
func (s *InMemoryStore) UpdateNode(node *NodeInfo) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.nodes[node.Endpoint]; !exists {
		return fmt.Errorf("node %s not found", node.Endpoint)
	}

	node.UpdatedAt = time.Now()
	s.nodes[node.Endpoint] = node

	s.logger.WithFields(logrus.Fields{
		"endpoint": node.Endpoint,
		"state":    node.State,
	}).Info("Updated node")

	return nil
}

// DeleteNode deletes a node
func (s *InMemoryStore) DeleteNode(endpoint string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.nodes[endpoint]; !exists {
		return fmt.Errorf("node %s not found", endpoint)
	}

	delete(s.nodes, endpoint)

	s.logger.WithField("endpoint", endpoint).Info("Deleted node")

	return nil
}

// GetIndexShards retrieves all shards for an index
func (s *InMemoryStore) GetIndexShards(indexName string) ([]*ShardInfo, error) {
	return s.GetShardsForIndex(indexName)
}

// GetShardDistribution returns the distribution of shards across nodes
func (s *InMemoryStore) GetShardDistribution(indexName string) (map[string][]int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	distribution := make(map[string][]int)

	for _, shard := range s.shards {
		if shard.IndexName == indexName {
			// Add primary shard
			distribution[shard.PrimaryNode] = append(distribution[shard.PrimaryNode], shard.ShardID)

			// Add replica shards
			for _, replicaNode := range shard.ReplicaNodes {
				distribution[replicaNode] = append(distribution[replicaNode], shard.ShardID)
			}
		}
	}

	return distribution, nil
}

// Health checks the health of the metadata store
func (s *InMemoryStore) Health() error {
	s.mu.RLock()
	defer s.mu.RUnlock()

	// Simple health check - just verify we can access the maps
	_ = len(s.shards)
	_ = len(s.nodes)

	return nil
}

// Close closes the metadata store
func (s *InMemoryStore) Close() error {
	s.logger.Info("Closing in-memory metadata store")
	return nil
}

// Manager provides high-level operations on the metadata store
type Manager struct {
	store  Store
	logger *logrus.Logger
}

// NewManager creates a new metadata manager
func NewManager(store Store, logger *logrus.Logger) *Manager {
	return &Manager{
		store:  store,
		logger: logger,
	}
}

// GetShardsForQuery returns the shards that should be queried for a given query
func (m *Manager) GetShardsForQuery(indexName string, routingKey string) ([]*ShardInfo, error) {
	shards, err := m.store.GetShardsForIndex(indexName)
	if err != nil {
		return nil, fmt.Errorf("failed to get shards for index %s: %w", indexName, err)
	}

	if routingKey == "" {
		// No routing key, return all shards
		return shards, nil
	}

	// With routing key, determine which shard to query
	// For now, use simple hash-based routing
	shardID := m.getShardForRouting(indexName, routingKey, len(shards))
	
	for _, shard := range shards {
		if shard.ShardID == shardID {
			return []*ShardInfo{shard}, nil
		}
	}

	return nil, fmt.Errorf("no shard found for routing key %s", routingKey)
}

// getShardForRouting determines which shard should handle a routing key
func (m *Manager) getShardForRouting(indexName string, routingKey string, numShards int) int {
	if numShards == 0 {
		return 0
	}

	// Simple hash-based routing
	hash := 0
	for _, char := range routingKey {
		hash = (hash*31 + int(char)) % numShards
	}
	return hash
}

// GetPrimaryNodeForShard returns the primary node for a shard
func (m *Manager) GetPrimaryNodeForShard(indexName string, shardID int) (string, error) {
	shard, err := m.store.GetShard(indexName, shardID)
	if err != nil {
		return "", err
	}

	return shard.PrimaryNode, nil
}

// GetReplicaNodesForShard returns the replica nodes for a shard
func (m *Manager) GetReplicaNodesForShard(indexName string, shardID int) ([]string, error) {
	shard, err := m.store.GetShard(indexName, shardID)
	if err != nil {
		return nil, err
	}

	return shard.ReplicaNodes, nil
}

// UpdateNodeHealth updates the health status of a node
func (m *Manager) UpdateNodeHealth(endpoint string, healthy bool) error {
	node, err := m.store.GetNode(endpoint)
	if err != nil {
		return err
	}

	if healthy {
		node.State = NodeStateActive
	} else {
		node.State = NodeStateInactive
	}

	node.LastSeen = time.Now()
	return m.store.UpdateNode(node)
} 