package types

import (
	"fmt"
	"time"
)

// Proto message types for DataNode communication
// These are simplified versions of the actual proto messages

// SearchRequest represents a search request to a DataNode
type SearchRequest struct {
	IndexName string            `json:"index_name"`
	Query     []byte            `json:"query"` // Serialized query DSL
	Size      int32             `json:"size"`
	From      int32             `json:"from"`
	ShardIds  []string          `json:"shard_ids"`
	Context   map[string]string `json:"context"`
}

// SearchResponse represents a search response from a DataNode
type SearchResponse struct {
	Results   []*SearchResult `json:"results"`
	TotalHits int32           `json:"total_hits"`
	MaxScore  float32         `json:"max_score"`
	TookMs    int64           `json:"took_ms"`
	Error     *Error          `json:"error,omitempty"`
}

// SearchResult represents a single search result
type SearchResult struct {
	Document   *Document       `json:"document"`
	Score      float32         `json:"score"`
	Highlights map[string][]byte `json:"highlights"`
}

// Document represents a document in the system
type Document struct {
	Id        string            `json:"id"`
	Fields    map[string][]byte `json:"fields"`
	Timestamp int64             `json:"timestamp"`
	Version   int64             `json:"version"`
}

// Error represents an error response
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Details string `json:"details,omitempty"`
}

// IndexRequest represents an index request to a DataNode
type IndexRequest struct {
	IndexName string    `json:"index_name"`
	Document  *Document `json:"document"`
	Upsert    bool      `json:"upsert"`
}

// IndexResponse represents an index response from a DataNode
type IndexResponse struct {
	DocumentId string `json:"document_id"`
	Version    int64  `json:"version"`
	Result     string `json:"result"` // "created", "updated"
	Error      *Error `json:"error,omitempty"`
}

// BulkIndexRequest represents a bulk index request to a DataNode
type BulkIndexRequest struct {
	IndexName  string          `json:"index_name"`
	Operations []*IndexRequest `json:"operations"`
}

// BulkIndexResponse represents a bulk index response from a DataNode
type BulkIndexResponse struct {
	Results             []*IndexResponse `json:"results"`
	TotalOperations     int32            `json:"total_operations"`
	SuccessfulOperations int32            `json:"successful_operations"`
	FailedOperations     int32            `json:"failed_operations"`
	TookMs               int64            `json:"took_ms"`
	Error                *Error           `json:"error,omitempty"`
}

// DeleteRequest represents a delete request to a DataNode
type DeleteRequest struct {
	IndexName  string `json:"index_name"`
	DocumentId string `json:"document_id"`
}

// DeleteResponse represents a delete response from a DataNode
type DeleteResponse struct {
	DocumentId string `json:"document_id"`
	Version    int64  `json:"version"`
	Result     string `json:"result"` // "deleted", "not_found"
	Error      *Error `json:"error,omitempty"`
}

// GetRequest represents a get request to a DataNode
type GetRequest struct {
	IndexName  string   `json:"index_name"`
	DocumentId string   `json:"document_id"`
	Fields     []string `json:"fields,omitempty"`
}

// GetResponse represents a get response from a DataNode
type GetResponse struct {
	Document *Document `json:"document,omitempty"`
	Found    bool      `json:"found"`
	Error    *Error    `json:"error,omitempty"`
}

// HealthRequest represents a health check request to a DataNode
type HealthRequest struct {
	Detailed bool `json:"detailed"`
}

// HealthResponse represents a health check response from a DataNode
type HealthResponse struct {
	Status   *HealthStatus     `json:"status"`
	ShardIds []string          `json:"shard_ids"`
	Metrics  map[string]string `json:"metrics"`
}

// HealthStatus represents the health status of a DataNode
type HealthStatus struct {
	Status    string            `json:"status"` // "healthy", "degraded", "unhealthy"
	Details   map[string]string `json:"details"`
	Timestamp int64             `json:"timestamp"`
}

// GetShardInfoRequest represents a shard info request to a DataNode
type GetShardInfoRequest struct {
	ShardIds []string `json:"shard_ids"`
}

// GetShardInfoResponse represents a shard info response from a DataNode
type GetShardInfoResponse struct {
	Shards []*ShardInfo `json:"shards"`
	Error  *Error       `json:"error,omitempty"`
}

// ShardInfo represents information about a shard
type ShardInfo struct {
	ShardId       string   `json:"shard_id"`
	IndexName     string   `json:"index_name"`
	State         string   `json:"state"` // "active", "inactive", "recovering"
	DocumentCount int64    `json:"document_count"`
	SizeBytes     int64    `json:"size_bytes"`
	ReplicaNodes  []string `json:"replica_nodes"`
	PrimaryNode   string   `json:"primary_node"`
}

// Helper functions for creating documents
func NewDocument(id string, fields map[string]interface{}) *Document {
	doc := &Document{
		Id:        id,
		Fields:    make(map[string][]byte),
		Timestamp: time.Now().Unix(),
		Version:   1,
	}

	// Convert fields to bytes (simplified - in real implementation would use proper serialization)
	for k, v := range fields {
		if str, ok := v.(string); ok {
			doc.Fields[k] = []byte(str)
		} else {
			// For now, just convert to string
			doc.Fields[k] = []byte(fmt.Sprintf("%v", v))
		}
	}

	return doc
}

// Helper function to convert map to document
func MapToDocument(id string, data map[string]interface{}) *Document {
	return NewDocument(id, data)
}

// Helper function to convert document to map
func DocumentToMap(doc *Document) map[string]interface{} {
	result := make(map[string]interface{})
	for k, v := range doc.Fields {
		result[k] = string(v)
	}
	return result
} 