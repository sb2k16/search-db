package types

import (
	"context"
	"fmt"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// DataNodeClient represents a connection to a DataNode
type DataNodeClient struct {
	Endpoint string
	Conn     *grpc.ClientConn
	LastSeen time.Time
	Healthy  bool
	client   DataNodeServiceClient
}

// DataNodeServiceClient defines the interface for DataNode operations
type DataNodeServiceClient interface {
	Search(ctx context.Context, req *SearchRequest) (*SearchResponse, error)
	Index(ctx context.Context, req *IndexRequest) (*IndexResponse, error)
	BulkIndex(ctx context.Context, req *BulkIndexRequest) (*BulkIndexResponse, error)
	Delete(ctx context.Context, req *DeleteRequest) (*DeleteResponse, error)
	Get(ctx context.Context, req *GetRequest) (*GetResponse, error)
	Health(ctx context.Context, req *HealthRequest) (*HealthResponse, error)
	GetShardInfo(ctx context.Context, req *GetShardInfoRequest) (*GetShardInfoResponse, error)
}

// Mock implementation for now - will be replaced with actual gRPC client
type mockDataNodeClient struct{}

func (m *mockDataNodeClient) Search(ctx context.Context, req *SearchRequest) (*SearchResponse, error) {
	return &SearchResponse{
		Results:   []*SearchResult{},
		TotalHits: 0,
		MaxScore:  0,
		TookMs:    0,
		Error:     nil,
	}, nil
}

func (m *mockDataNodeClient) Index(ctx context.Context, req *IndexRequest) (*IndexResponse, error) {
	return &IndexResponse{
		DocumentId: req.Document.Id,
		Version:    1,
		Result:     "created",
		Error:      nil,
	}, nil
}

func (m *mockDataNodeClient) BulkIndex(ctx context.Context, req *BulkIndexRequest) (*BulkIndexResponse, error) {
	results := make([]*IndexResponse, len(req.Operations))
	for i, op := range req.Operations {
		results[i] = &IndexResponse{
			DocumentId: op.Document.Id,
			Version:    1,
			Result:     "created",
			Error:      nil,
		}
	}
	return &BulkIndexResponse{
		Results:             results,
		TotalOperations:     int32(len(req.Operations)),
		SuccessfulOperations: int32(len(req.Operations)),
		FailedOperations:    0,
		TookMs:              0,
		Error:               nil,
	}, nil
}

func (m *mockDataNodeClient) Delete(ctx context.Context, req *DeleteRequest) (*DeleteResponse, error) {
	return &DeleteResponse{
		DocumentId: req.DocumentId,
		Version:    1,
		Result:     "deleted",
		Error:      nil,
	}, nil
}

func (m *mockDataNodeClient) Get(ctx context.Context, req *GetRequest) (*GetResponse, error) {
	return &GetResponse{
		Document: nil,
		Found:    false,
		Error:    nil,
	}, nil
}

func (m *mockDataNodeClient) Health(ctx context.Context, req *HealthRequest) (*HealthResponse, error) {
	return &HealthResponse{
		Status: &HealthStatus{
			Status:    "healthy",
			Details:   map[string]string{},
			Timestamp: time.Now().Unix(),
		},
		ShardIds: []string{},
		Metrics:  map[string]string{},
	}, nil
}

func (m *mockDataNodeClient) GetShardInfo(ctx context.Context, req *GetShardInfoRequest) (*GetShardInfoResponse, error) {
	return &GetShardInfoResponse{
		Shards: []*ShardInfo{},
		Error:  nil,
	}, nil
}

// NewDataNodeClient creates a new DataNode client
func NewDataNodeClient(endpoint string) (*DataNodeClient, error) {
	// For now, use mock client until gRPC is properly set up
	client := &DataNodeClient{
		Endpoint: endpoint,
		LastSeen: time.Now(),
		Healthy:  true,
		client:   &mockDataNodeClient{},
	}

	// Try to establish gRPC connection (will be used later)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	conn, err := grpc.DialContext(ctx, endpoint, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		// For now, just log the error but don't fail
		fmt.Printf("Warning: Could not connect to DataNode %s: %v\n", endpoint, err)
	} else {
		client.Conn = conn
	}

	return client, nil
}

// Close closes the DataNode client connection
func (c *DataNodeClient) Close() error {
	if c.Conn != nil {
		return c.Conn.Close()
	}
	return nil
}

// IsHealthy checks if the DataNode is healthy
func (c *DataNodeClient) IsHealthy() bool {
	return c.Healthy && time.Since(c.LastSeen) < 2*time.Minute
}

// UpdateHealth updates the health status
func (c *DataNodeClient) UpdateHealth(healthy bool) {
	c.Healthy = healthy
	if healthy {
		c.LastSeen = time.Now()
	}
} 