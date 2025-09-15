package server

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"neurfind/datanode/storage"
	proto "neurfind/proto/datanode"
	commonProto "neurfind/proto/common"

	"github.com/sirupsen/logrus"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// DataNodeServer implements the DataNodeService gRPC interface
type DataNodeServer struct {
	proto.UnimplementedDataNodeServiceServer
	storageEngine *storage.Engine
	logger        *logrus.Logger
}

// NewDataNodeServer creates a new DataNode server
func NewDataNodeServer(storageEngine *storage.Engine) *DataNodeServer {
	return &DataNodeServer{
		storageEngine: storageEngine,
		logger:        logrus.New(),
	}
}

// Search implements the Search RPC method
func (s *DataNodeServer) Search(ctx context.Context, req *proto.SearchRequest) (*proto.SearchResponse, error) {
	s.logger.WithFields(logrus.Fields{
		"index_name": req.IndexName,
		"size":       req.Size,
		"from":       req.From,
	}).Info("Processing search request")

	startTime := time.Now()

	// Parse query from bytes
	var query map[string]interface{}
	if err := json.Unmarshal(req.Query, &query); err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "Failed to parse query: %v", err)
	}

	// Execute search
	results, totalHits, maxScore, err := s.storageEngine.Search(ctx, req.IndexName, query, int(req.Size), int(req.From))
	if err != nil {
		s.logger.WithError(err).Error("Search failed")
		return nil, status.Errorf(codes.Internal, "Search failed: %v", err)
	}

	// Convert results to protobuf format
	protoResults := make([]*commonProto.SearchResult, len(results))
	for i, result := range results {
		protoResults[i] = &commonProto.SearchResult{
			Document: &commonProto.Document{
				Id:        result.Document.ID,
				Fields:    result.Document.Fields,
				Timestamp: result.Document.Timestamp,
				Version:   result.Document.Version,
			},
			Score:      result.Score,
			Highlights: result.Highlights,
		}
	}

	tookMs := time.Since(startTime).Milliseconds()

	s.logger.WithFields(logrus.Fields{
		"total_hits": totalHits,
		"took_ms":    tookMs,
	}).Info("Search completed")

	return &proto.SearchResponse{
		Results:   protoResults,
		TotalHits: int32(totalHits),
		MaxScore:  maxScore,
		TookMs:    tookMs,
	}, nil
}

// Index implements the Index RPC method
func (s *DataNodeServer) Index(ctx context.Context, req *proto.IndexRequest) (*proto.IndexResponse, error) {
	s.logger.WithFields(logrus.Fields{
		"index_name": req.IndexName,
		"document_id": req.Document.Id,
	}).Info("Processing index request")

	// Convert protobuf document to internal format
	doc := &storage.Document{
		ID:        req.Document.Id,
		Fields:    req.Document.Fields,
		Timestamp: req.Document.Timestamp,
		Version:   req.Document.Version,
	}

	// Index document
	documentID, version, result, err := s.storageEngine.Index(ctx, req.IndexName, doc, req.Upsert)
	if err != nil {
		s.logger.WithError(err).Error("Index failed")
		return nil, status.Errorf(codes.Internal, "Index failed: %v", err)
	}

	s.logger.WithFields(logrus.Fields{
		"document_id": documentID,
		"result":      result,
	}).Info("Index completed")

	return &proto.IndexResponse{
		DocumentId: documentID,
		Version:    version,
		Result:     result,
	}, nil
}

// BulkIndex implements the BulkIndex RPC method
func (s *DataNodeServer) BulkIndex(ctx context.Context, req *proto.BulkIndexRequest) (*proto.BulkIndexResponse, error) {
	s.logger.WithFields(logrus.Fields{
		"index_name": req.IndexName,
		"operations": len(req.Operations),
	}).Info("Processing bulk index request")

	startTime := time.Now()

	// Convert operations to internal format
	operations := make([]*storage.IndexOperation, len(req.Operations))
	for i, op := range req.Operations {
		operations[i] = &storage.IndexOperation{
			Document: &storage.Document{
				ID:        op.Document.Id,
				Fields:    op.Document.Fields,
				Timestamp: op.Document.Timestamp,
				Version:   op.Document.Version,
			},
			Upsert: op.Upsert,
		}
	}

	// Execute bulk index
	results, totalOps, successfulOps, failedOps, err := s.storageEngine.BulkIndex(ctx, req.IndexName, operations)
	if err != nil {
		s.logger.WithError(err).Error("Bulk index failed")
		return nil, status.Errorf(codes.Internal, "Bulk index failed: %v", err)
	}

	// Convert results to protobuf format
	protoResults := make([]*proto.IndexResponse, len(results))
	for i, result := range results {
		protoResults[i] = &proto.IndexResponse{
			DocumentId: result.DocumentID,
			Version:    result.Version,
			Result:     result.Result,
		}
	}

	tookMs := time.Since(startTime).Milliseconds()

	s.logger.WithFields(logrus.Fields{
		"total_ops":        totalOps,
		"successful_ops":   successfulOps,
		"failed_ops":       failedOps,
		"took_ms":          tookMs,
	}).Info("Bulk index completed")

	return &proto.BulkIndexResponse{
		Results:            protoResults,
		TotalOperations:    int32(totalOps),
		SuccessfulOperations: int32(successfulOps),
		FailedOperations:   int32(failedOps),
		TookMs:            tookMs,
	}, nil
}

// Delete implements the Delete RPC method
func (s *DataNodeServer) Delete(ctx context.Context, req *proto.DeleteRequest) (*proto.DeleteResponse, error) {
	s.logger.WithFields(logrus.Fields{
		"index_name": req.IndexName,
		"document_id": req.DocumentId,
	}).Info("Processing delete request")

	// Delete document
	documentID, version, result, err := s.storageEngine.Delete(ctx, req.IndexName, req.DocumentId)
	if err != nil {
		s.logger.WithError(err).Error("Delete failed")
		return nil, status.Errorf(codes.Internal, "Delete failed: %v", err)
	}

	s.logger.WithFields(logrus.Fields{
		"document_id": documentID,
		"result":      result,
	}).Info("Delete completed")

	return &proto.DeleteResponse{
		DocumentId: documentID,
		Version:    version,
		Result:     result,
	}, nil
}

// Get implements the Get RPC method
func (s *DataNodeServer) Get(ctx context.Context, req *proto.GetRequest) (*proto.GetResponse, error) {
	s.logger.WithFields(logrus.Fields{
		"index_name": req.IndexName,
		"document_id": req.DocumentId,
	}).Info("Processing get request")

	// Get document
	doc, found, err := s.storageEngine.Get(ctx, req.IndexName, req.DocumentId, req.Fields)
	if err != nil {
		s.logger.WithError(err).Error("Get failed")
		return nil, status.Errorf(codes.Internal, "Get failed: %v", err)
	}

	if !found {
		return &proto.GetResponse{
			Found: false,
		}, nil
	}

	// Convert to protobuf format
	protoDoc := &commonProto.Document{
		Id:        doc.ID,
		Fields:    doc.Fields,
		Timestamp: doc.Timestamp,
		Version:   doc.Version,
	}

	s.logger.WithField("document_id", doc.ID).Info("Get completed")

	return &proto.GetResponse{
		Document: protoDoc,
		Found:    true,
	}, nil
}

// Health implements the Health RPC method
func (s *DataNodeServer) Health(ctx context.Context, req *proto.HealthRequest) (*proto.HealthResponse, error) {
	s.logger.Debug("Processing health check request")

	// Get health status
	status, shardIDs, metrics, err := s.storageEngine.Health(ctx, req.Detailed)
	if err != nil {
		s.logger.WithError(err).Error("Health check failed")
		return nil, status.Errorf(codes.Internal, "Health check failed: %v", err)
	}

	// Convert to protobuf format
	protoStatus := &commonProto.HealthStatus{
		Status:    status.Status,
		Details:   status.Details,
		Timestamp: status.Timestamp,
	}

	s.logger.WithField("status", status.Status).Debug("Health check completed")

	return &proto.HealthResponse{
		Status:   protoStatus,
		ShardIds: shardIDs,
		Metrics:  metrics,
	}, nil
}

// GetShardInfo implements the GetShardInfo RPC method
func (s *DataNodeServer) GetShardInfo(ctx context.Context, req *proto.GetShardInfoRequest) (*proto.GetShardInfoResponse, error) {
	s.logger.WithFields(logrus.Fields{
		"shard_ids": req.ShardIds,
	}).Info("Processing get shard info request")

	// Get shard information
	shards, err := s.storageEngine.GetShardInfo(ctx, req.ShardIds)
	if err != nil {
		s.logger.WithError(err).Error("Get shard info failed")
		return nil, status.Errorf(codes.Internal, "Get shard info failed: %v", err)
	}

	// Convert to protobuf format
	protoShards := make([]*proto.ShardInfo, len(shards))
	for i, shard := range shards {
		protoShards[i] = &proto.ShardInfo{
			ShardId:       shard.ShardID,
			IndexName:     shard.IndexName,
			State:         shard.State,
			DocumentCount: shard.DocumentCount,
			SizeBytes:     shard.SizeBytes,
			ReplicaNodes:  shard.ReplicaNodes,
			PrimaryNode:   shard.PrimaryNode,
		}
	}

	s.logger.WithField("shard_count", len(shards)).Info("Get shard info completed")

	return &proto.GetShardInfoResponse{
		Shards: protoShards,
	}, nil
} 