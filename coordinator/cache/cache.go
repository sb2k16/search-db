package cache

import (
	"context"
	"fmt"
	"sync"
	"time"

	"neurfind/coordinator/metadata"

	"github.com/sirupsen/logrus"
)

// CacheEntry represents a cached entry with TTL
type CacheEntry struct {
	Data      interface{}
	ExpiresAt time.Time
}

// Cache provides a thread-safe cache with TTL
type Cache struct {
	data   map[string]*CacheEntry
	mu     sync.RWMutex
	logger *logrus.Logger
}

// NewCache creates a new cache instance
func NewCache(logger *logrus.Logger) *Cache {
	cache := &Cache{
		data:   make(map[string]*CacheEntry),
		logger: logger,
	}

	// Start cleanup goroutine
	go cache.cleanup()

	return cache
}

// Get retrieves a value from cache
func (c *Cache) Get(key string) (interface{}, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	entry, exists := c.data[key]
	if !exists {
		return nil, false
	}

	// Check if entry has expired
	if time.Now().After(entry.ExpiresAt) {
		// Entry has expired, remove it
		c.mu.RUnlock()
		c.mu.Lock()
		delete(c.data, key)
		c.mu.Unlock()
		c.mu.RLock()
		return nil, false
	}

	return entry.Data, true
}

// Set stores a value in cache with TTL
func (c *Cache) Set(key string, value interface{}, ttl time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.data[key] = &CacheEntry{
		Data:      value,
		ExpiresAt: time.Now().Add(ttl),
	}

	c.logger.WithFields(logrus.Fields{
		"key": key,
		"ttl": ttl,
	}).Debug("Cached entry")
}

// Delete removes a key from cache
func (c *Cache) Delete(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	delete(c.data, key)

	c.logger.WithField("key", key).Debug("Deleted cache entry")
}

// Clear removes all entries from cache
func (c *Cache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.data = make(map[string]*CacheEntry)

	c.logger.Info("Cleared cache")
}

// Size returns the number of entries in cache
func (c *Cache) Size() int {
	c.mu.RLock()
	defer c.mu.RUnlock()

	return len(c.data)
}

// cleanup removes expired entries periodically
func (c *Cache) cleanup() {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()

	for range ticker.C {
		c.cleanupExpired()
	}
}

// cleanupExpired removes all expired entries
func (c *Cache) cleanupExpired() {
	c.mu.Lock()
	defer c.mu.Unlock()

	now := time.Now()
	removed := 0

	for key, entry := range c.data {
		if now.After(entry.ExpiresAt) {
			delete(c.data, key)
			removed++
		}
	}

	if removed > 0 {
		c.logger.WithField("removed", removed).Debug("Cleaned up expired cache entries")
	}
}

// MetadataCache provides caching for metadata operations
type MetadataCache struct {
	cache  *Cache
	store  metadata.Store
	logger *logrus.Logger

	// Cache TTLs
	shardTTL    time.Duration
	nodeTTL     time.Duration
	indexTTL    time.Duration
	distributionTTL time.Duration
}

// NewMetadataCache creates a new metadata cache
func NewMetadataCache(store metadata.Store, logger *logrus.Logger) *MetadataCache {
	return &MetadataCache{
		cache:  NewCache(logger),
		store:  store,
		logger: logger,

		// Default TTLs
		shardTTL:        30 * time.Second,
		nodeTTL:         60 * time.Second,
		indexTTL:        5 * time.Minute,
		distributionTTL: 2 * time.Minute,
	}
}

// GetShard retrieves a shard with caching
func (mc *MetadataCache) GetShard(indexName string, shardID int) (*metadata.ShardInfo, error) {
	key := fmt.Sprintf("shard:%s:%d", indexName, shardID)

	// Try cache first
	if cached, found := mc.cache.Get(key); found {
		if shard, ok := cached.(*metadata.ShardInfo); ok {
			mc.logger.WithFields(logrus.Fields{
				"index":   indexName,
				"shard_id": shardID,
			}).Debug("Cache hit for shard")
			return shard, nil
		}
	}

	// Cache miss, fetch from store
	shard, err := mc.store.GetShard(indexName, shardID)
	if err != nil {
		return nil, err
	}

	// Cache the result
	mc.cache.Set(key, shard, mc.shardTTL)

	mc.logger.WithFields(logrus.Fields{
		"index":   indexName,
		"shard_id": shardID,
	}).Debug("Cache miss for shard, fetched from store")

	return shard, nil
}

// GetShardsForIndex retrieves all shards for an index with caching
func (mc *MetadataCache) GetShardsForIndex(indexName string) ([]*metadata.ShardInfo, error) {
	key := fmt.Sprintf("index_shards:%s", indexName)

	// Try cache first
	if cached, found := mc.cache.Get(key); found {
		if shards, ok := cached.([]*metadata.ShardInfo); ok {
			mc.logger.WithField("index", indexName).Debug("Cache hit for index shards")
			return shards, nil
		}
	}

	// Cache miss, fetch from store
	shards, err := mc.store.GetShardsForIndex(indexName)
	if err != nil {
		return nil, err
	}

	// Cache the result
	mc.cache.Set(key, shards, mc.indexTTL)

	mc.logger.WithField("index", indexName).Debug("Cache miss for index shards, fetched from store")

	return shards, nil
}

// GetNode retrieves a node with caching
func (mc *MetadataCache) GetNode(endpoint string) (*metadata.NodeInfo, error) {
	key := fmt.Sprintf("node:%s", endpoint)

	// Try cache first
	if cached, found := mc.cache.Get(key); found {
		if node, ok := cached.(*metadata.NodeInfo); ok {
			mc.logger.WithField("endpoint", endpoint).Debug("Cache hit for node")
			return node, nil
		}
	}

	// Cache miss, fetch from store
	node, err := mc.store.GetNode(endpoint)
	if err != nil {
		return nil, err
	}

	// Cache the result
	mc.cache.Set(key, node, mc.nodeTTL)

	mc.logger.WithField("endpoint", endpoint).Debug("Cache miss for node, fetched from store")

	return node, nil
}

// GetAllNodes retrieves all nodes with caching
func (mc *MetadataCache) GetAllNodes() ([]*metadata.NodeInfo, error) {
	key := "all_nodes"

	// Try cache first
	if cached, found := mc.cache.Get(key); found {
		if nodes, ok := cached.([]*metadata.NodeInfo); ok {
			mc.logger.Debug("Cache hit for all nodes")
			return nodes, nil
		}
	}

	// Cache miss, fetch from store
	nodes, err := mc.store.GetAllNodes()
	if err != nil {
		return nil, err
	}

	// Cache the result
	mc.cache.Set(key, nodes, mc.nodeTTL)

	mc.logger.Debug("Cache miss for all nodes, fetched from store")

	return nodes, nil
}

// GetShardDistribution retrieves shard distribution with caching
func (mc *MetadataCache) GetShardDistribution(indexName string) (map[string][]int, error) {
	key := fmt.Sprintf("distribution:%s", indexName)

	// Try cache first
	if cached, found := mc.cache.Get(key); found {
		if distribution, ok := cached.(map[string][]int); ok {
			mc.logger.WithField("index", indexName).Debug("Cache hit for shard distribution")
			return distribution, nil
		}
	}

	// Cache miss, fetch from store
	distribution, err := mc.store.GetShardDistribution(indexName)
	if err != nil {
		return nil, err
	}

	// Cache the result
	mc.cache.Set(key, distribution, mc.distributionTTL)

	mc.logger.WithField("index", indexName).Debug("Cache miss for shard distribution, fetched from store")

	return distribution, nil
}

// InvalidateShard invalidates cache for a specific shard
func (mc *MetadataCache) InvalidateShard(indexName string, shardID int) {
	key := fmt.Sprintf("shard:%s:%d", indexName, shardID)
	mc.cache.Delete(key)

	// Also invalidate index-level cache
	indexKey := fmt.Sprintf("index_shards:%s", indexName)
	mc.cache.Delete(indexKey)

	// Invalidate distribution cache
	distKey := fmt.Sprintf("distribution:%s", indexName)
	mc.cache.Delete(distKey)

	mc.logger.WithFields(logrus.Fields{
		"index":   indexName,
		"shard_id": shardID,
	}).Debug("Invalidated shard cache")
}

// InvalidateNode invalidates cache for a specific node
func (mc *MetadataCache) InvalidateNode(endpoint string) {
	key := fmt.Sprintf("node:%s", endpoint)
	mc.cache.Delete(key)

	// Invalidate all nodes cache
	allNodesKey := "all_nodes"
	mc.cache.Delete(allNodesKey)

	mc.logger.WithField("endpoint", endpoint).Debug("Invalidated node cache")
}

// InvalidateIndex invalidates all cache entries for an index
func (mc *MetadataCache) InvalidateIndex(indexName string) {
	// Invalidate index shards
	indexKey := fmt.Sprintf("index_shards:%s", indexName)
	mc.cache.Delete(indexKey)

	// Invalidate distribution
	distKey := fmt.Sprintf("distribution:%s", indexName)
	mc.cache.Delete(distKey)

	// Invalidate all shards for this index
	// This is a bit inefficient but ensures consistency
	shards, err := mc.store.GetShardsForIndex(indexName)
	if err == nil {
		for _, shard := range shards {
			shardKey := fmt.Sprintf("shard:%s:%d", indexName, shard.ShardID)
			mc.cache.Delete(shardKey)
		}
	}

	mc.logger.WithField("index", indexName).Debug("Invalidated index cache")
}

// SetTTL sets the TTL for different cache types
func (mc *MetadataCache) SetTTL(cacheType string, ttl time.Duration) {
	switch cacheType {
	case "shard":
		mc.shardTTL = ttl
	case "node":
		mc.nodeTTL = ttl
	case "index":
		mc.indexTTL = ttl
	case "distribution":
		mc.distributionTTL = ttl
	default:
		mc.logger.WithField("cache_type", cacheType).Warn("Unknown cache type for TTL setting")
	}

	mc.logger.WithFields(logrus.Fields{
		"cache_type": cacheType,
		"ttl":        ttl,
	}).Info("Updated cache TTL")
}

// GetStats returns cache statistics
func (mc *MetadataCache) GetStats() map[string]interface{} {
	return map[string]interface{}{
		"size": mc.cache.Size(),
		"ttls": map[string]interface{}{
			"shard":        mc.shardTTL,
			"node":         mc.nodeTTL,
			"index":        mc.indexTTL,
			"distribution": mc.distributionTTL,
		},
	}
}

// Clear clears all cache entries
func (mc *MetadataCache) Clear() {
	mc.cache.Clear()
	mc.logger.Info("Cleared metadata cache")
} 