# NeuraFind API Implementation Guide

## Table of Contents

1. [Overview](#overview)
2. [REST API Implementation](#rest-api-implementation)
3. [gRPC API Implementation](#grpc-api-implementation)
4. [Query Processing Engine](#query-processing-engine)
5. [Schema Management](#schema-management)
6. [Result Aggregation](#result-aggregation)
7. [Error Handling](#error-handling)
8. [Performance Optimization](#performance-optimization)
9. [Testing Strategy](#testing-strategy)
10. [API Documentation](#api-documentation)

---

## Overview

The NeuraFind API provides both REST and gRPC interfaces for interacting with the distributed search system. The REST API is designed to be compatible with Elasticsearch, while the gRPC API provides high-performance internal communication.

### API Architecture

```mermaid
graph TB
    Client[Client Applications] --> REST[REST API]
    Client --> gRPC[gRPC API]
    
    REST --> Handler[REST Handler]
    gRPC --> gRPCHandler[gRPC Handler]
    
    Handler --> Service[Coordinator Service]
    gRPCHandler --> Service
    
    Service --> Router[Query Router]
    Service --> Schema[Schema Manager]
    Service --> Cache[Result Cache]
    
    Router --> DataNode1[DataNode 1]
    Router --> DataNode2[DataNode 2]
    Router --> DataNodeN[DataNode N]
```

---

## REST API Implementation

### API Handler Structure

```go
type Handler struct {
    service    *service.CoordinatorService
    logger     *logrus.Logger
    validator  *validator.Validate
    cache      cache.Cache
}

func NewHandler(service *service.CoordinatorService, logger *logrus.Logger) *Handler {
    return &Handler{
        service:   service,
        logger:    logger,
        validator: validator.New(),
        cache:     cache.NewRedisCache(),
    }
}
```

### Document Operations

#### Index Document

```go
func (h *Handler) IndexDocument(c *gin.Context) {
    var req IndexDocumentRequest
    if err := c.ShouldBindJSON(&req); err != nil {
        h.logger.WithError(err).Error("Failed to bind request")
        c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
        return
    }

    // Validate request
    if err := h.validator.Struct(req); err != nil {
        c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
        return
    }

    // Generate document ID if not provided
    if req.ID == "" {
        req.ID = generateDocumentID()
    }

    // Create document
    document := &common.Document{
        Id:        req.ID,
        Fields:    serializeFields(req.Document),
        Timestamp: time.Now().Unix(),
        Version:   1,
    }

    // Index document
    resp, err := h.service.Index(c.Request.Context(), &coordinator.IndexRequest{
        IndexName: c.Param("index_name"),
        Document:  document,
        Upsert:    true,
    })
    if err != nil {
        h.logger.WithError(err).Error("Failed to index document")
        c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
        return
    }

    c.JSON(http.StatusCreated, gin.H{
        "_index":   c.Param("index_name"),
        "_id":      resp.DocumentId,
        "_version": resp.Version,
        "result":   resp.Result,
    })
}
```

#### Search Documents

```go
func (h *Handler) SearchDocuments(c *gin.Context) {
    var req SearchRequest
    if err := c.ShouldBindJSON(&req); err != nil {
        h.logger.WithError(err).Error("Failed to bind request")
        c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
        return
    }

    // Parse query
    query, err := h.parseQuery(req.Query)
    if err != nil {
        c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
        return
    }

    // Check cache
    cacheKey := h.generateCacheKey(c.Param("index_name"), req)
    if cached, found := h.cache.Get(cacheKey); found {
        c.JSON(http.StatusOK, cached)
        return
    }

    // Execute search
    resp, err := h.service.Search(c.Request.Context(), &coordinator.SearchRequest{
        IndexName: c.Param("index_name"),
        Query:     query,
        Size:      int32(req.Size),
        From:      int32(req.From),
    })
    if err != nil {
        h.logger.WithError(err).Error("Failed to search documents")
        c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
        return
    }

    // Format response
    response := h.formatSearchResponse(resp)
    
    // Cache result
    h.cache.Set(cacheKey, response, 5*time.Minute)

    c.JSON(http.StatusOK, response)
}
```

#### Get Document

```go
func (h *Handler) GetDocument(c *gin.Context) {
    indexName := c.Param("index_name")
    documentID := c.Param("document_id")

    resp, err := h.service.Get(c.Request.Context(), &coordinator.GetRequest{
        IndexName: indexName,
        DocumentId: documentID,
    })
    if err != nil {
        h.logger.WithError(err).Error("Failed to get document")
        c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
        return
    }

    if !resp.Found {
        c.JSON(http.StatusNotFound, gin.H{"found": false})
        return
    }

    c.JSON(http.StatusOK, gin.H{
        "_index":   indexName,
        "_id":      documentID,
        "_version": resp.Document.Version,
        "_source":  deserializeFields(resp.Document.Fields),
        "found":    true,
    })
}
```

#### Delete Document

```go
func (h *Handler) DeleteDocument(c *gin.Context) {
    indexName := c.Param("index_name")
    documentID := c.Param("document_id")

    resp, err := h.service.Delete(c.Request.Context(), &coordinator.DeleteRequest{
        IndexName:  indexName,
        DocumentId: documentID,
    })
    if err != nil {
        h.logger.WithError(err).Error("Failed to delete document")
        c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
        return
    }

    if resp.Result == "not_found" {
        c.JSON(http.StatusNotFound, gin.H{"found": false})
        return
    }

    c.JSON(http.StatusOK, gin.H{
        "_index": indexName,
        "_id":    documentID,
        "result": resp.Result,
    })
}
```

### Schema Management

#### Get Schema

```go
func (h *Handler) GetSchema(c *gin.Context) {
    indexName := c.Param("index_name")

    resp, err := h.service.GetSchema(c.Request.Context(), &coordinator.GetSchemaRequest{
        IndexName: indexName,
    })
    if err != nil {
        h.logger.WithError(err).Error("Failed to get schema")
        c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
        return
    }

    schema, err := deserializeSchema(resp.Schema)
    if err != nil {
        c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
        return
    }

    c.JSON(http.StatusOK, schema)
}
```

#### Update Schema

```go
func (h *Handler) UpdateSchema(c *gin.Context) {
    var req UpdateSchemaRequest
    if err := c.ShouldBindJSON(&req); err != nil {
        h.logger.WithError(err).Error("Failed to bind request")
        c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
        return
    }

    // Validate schema
    if err := h.validateSchema(req.Schema); err != nil {
        c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
        return
    }

    // Serialize schema
    schemaBytes, err := serializeSchema(req.Schema)
    if err != nil {
        c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
        return
    }

    resp, err := h.service.UpdateSchema(c.Request.Context(), &coordinator.SchemaRequest{
        IndexName: c.Param("index_name"),
        Schema:    schemaBytes,
    })
    if err != nil {
        h.logger.WithError(err).Error("Failed to update schema")
        c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
        return
    }

    c.JSON(http.StatusOK, gin.H{
        "acknowledged": resp.Acknowledged,
        "index":        resp.IndexName,
    })
}
```

### Cluster Operations

#### Cluster Health

```go
func (h *Handler) ClusterHealth(c *gin.Context) {
    resp, err := h.service.GetClusterInfo(c.Request.Context(), &coordinator.GetClusterInfoRequest{
        Detailed: true,
    })
    if err != nil {
        h.logger.WithError(err).Error("Failed to get cluster info")
        c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
        return
    }

    c.JSON(http.StatusOK, gin.H{
        "status":         resp.Cluster.Status,
        "healthy_nodes":  resp.Cluster.HealthyNodes,
        "total_nodes":    resp.Cluster.TotalNodes,
        "timestamp":      resp.Cluster.Timestamp,
    })
}
```

#### Get Nodes

```go
func (h *Handler) GetNodes(c *gin.Context) {
    resp, err := h.service.GetClusterInfo(c.Request.Context(), &coordinator.GetClusterInfoRequest{
        Detailed: true,
    })
    if err != nil {
        h.logger.WithError(err).Error("Failed to get cluster info")
        c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
        return
    }

    nodes := make([]gin.H, len(resp.Cluster.Nodes))
    for i, node := range resp.Cluster.Nodes {
        nodes[i] = gin.H{
            "endpoint":  node.Endpoint,
            "healthy":   node.Healthy,
            "last_seen": node.LastSeen,
            "type":      node.Type,
        }
    }

    c.JSON(http.StatusOK, gin.H{
        "nodes":     nodes,
        "timestamp": resp.Cluster.Timestamp,
    })
}
```

---

## gRPC API Implementation

### gRPC Server Implementation

```go
type GRPCServer struct {
    coordinatorService *service.CoordinatorService
    logger            *logrus.Logger
}

func NewGRPCServer(coordinatorService *service.CoordinatorService) *GRPCServer {
    return &GRPCServer{
        coordinatorService: coordinatorService,
        logger:            logrus.New(),
    }
}

func (s *GRPCServer) Search(ctx context.Context, req *coordinator.SearchRequest) (*coordinator.SearchResponse, error) {
    s.logger.WithFields(logrus.Fields{
        "index_name": req.IndexName,
        "size":       req.Size,
    }).Info("Processing search request")

    return s.coordinatorService.Search(ctx, req)
}

func (s *GRPCServer) Index(ctx context.Context, req *coordinator.IndexRequest) (*coordinator.IndexResponse, error) {
    s.logger.WithFields(logrus.Fields{
        "index_name":  req.IndexName,
        "document_id": req.Document.Id,
    }).Info("Processing index request")

    return s.coordinatorService.Index(ctx, req)
}

func (s *GRPCServer) BulkIndex(ctx context.Context, req *coordinator.BulkIndexRequest) (*coordinator.BulkIndexResponse, error) {
    s.logger.WithField("operation_count", len(req.Operations)).Info("Processing bulk index request")

    return s.coordinatorService.BulkIndex(ctx, req)
}

func (s *GRPCServer) Delete(ctx context.Context, req *coordinator.DeleteRequest) (*coordinator.DeleteResponse, error) {
    s.logger.WithFields(logrus.Fields{
        "index_name":  req.IndexName,
        "document_id": req.DocumentId,
    }).Info("Processing delete request")

    return s.coordinatorService.Delete(ctx, req)
}

func (s *GRPCServer) Get(ctx context.Context, req *coordinator.GetRequest) (*coordinator.GetResponse, error) {
    s.logger.WithFields(logrus.Fields{
        "index_name":  req.IndexName,
        "document_id": req.DocumentId,
    }).Info("Processing get request")

    return s.coordinatorService.Get(ctx, req)
}

func (s *GRPCServer) Health(ctx context.Context, req *coordinator.HealthRequest) (*coordinator.HealthResponse, error) {
    return s.coordinatorService.Health(ctx, req)
}

func (s *GRPCServer) GetClusterInfo(ctx context.Context, req *coordinator.GetClusterInfoRequest) (*coordinator.GetClusterInfoResponse, error) {
    return s.coordinatorService.GetClusterInfo(ctx, req)
}

func (s *GRPCServer) UpdateSchema(ctx context.Context, req *coordinator.SchemaRequest) (*coordinator.SchemaResponse, error) {
    s.logger.WithField("index_name", req.IndexName).Info("Processing update schema request")

    return s.coordinatorService.UpdateSchema(ctx, req)
}

func (s *GRPCServer) GetSchema(ctx context.Context, req *coordinator.GetSchemaRequest) (*coordinator.GetSchemaResponse, error) {
    s.logger.WithField("index_name", req.IndexName).Info("Processing get schema request")

    return s.coordinatorService.GetSchema(ctx, req)
}
```

---

## Query Processing Engine

### Query Parser

```go
type QueryParser struct {
    logger *logrus.Logger
}

func NewQueryParser(logger *logrus.Logger) *QueryParser {
    return &QueryParser{logger: logger}
}

func (p *QueryParser) ParseQuery(queryBytes []byte) (*Query, error) {
    var queryMap map[string]interface{}
    if err := json.Unmarshal(queryBytes, &queryMap); err != nil {
        return nil, fmt.Errorf("failed to parse query: %w", err)
    }

    return p.parseQueryMap(queryMap)
}

func (p *QueryParser) parseQueryMap(queryMap map[string]interface{}) (*Query, error) {
    if len(queryMap) != 1 {
        return nil, fmt.Errorf("query must have exactly one top-level clause")
    }

    for clauseType, clauseValue := range queryMap {
        switch clauseType {
        case "match":
            return p.parseMatchQuery(clauseValue)
        case "term":
            return p.parseTermQuery(clauseValue)
        case "range":
            return p.parseRangeQuery(clauseValue)
        case "bool":
            return p.parseBoolQuery(clauseValue)
        case "hybrid":
            return p.parseHybridQuery(clauseValue)
        case "vector":
            return p.parseVectorQuery(clauseValue)
        default:
            return nil, fmt.Errorf("unsupported query type: %s", clauseType)
        }
    }

    return nil, fmt.Errorf("empty query")
}
```

### Query Types

#### Match Query

```go
func (p *QueryParser) parseMatchQuery(clauseValue interface{}) (*Query, error) {
    clauseMap, ok := clauseValue.(map[string]interface{})
    if !ok {
        return nil, fmt.Errorf("match query must be an object")
    }

    if len(clauseMap) != 1 {
        return nil, fmt.Errorf("match query must have exactly one field")
    }

    for field, value := range clauseMap {
        queryText, ok := value.(string)
        if !ok {
            return nil, fmt.Errorf("match query value must be a string")
        }

        return &Query{
            Type: QueryTypeMatch,
            Field: field,
            Value: queryText,
        }, nil
    }

    return nil, fmt.Errorf("empty match query")
}
```

#### Vector Query

```go
func (p *QueryParser) parseVectorQuery(clauseValue interface{}) (*Query, error) {
    clauseMap, ok := clauseValue.(map[string]interface{})
    if !ok {
        return nil, fmt.Errorf("vector query must be an object")
    }

    field, ok := clauseMap["field"].(string)
    if !ok {
        return nil, fmt.Errorf("vector query must have 'field' property")
    }

    queryVector, ok := clauseMap["query_vector"].([]interface{})
    if !ok {
        return nil, fmt.Errorf("vector query must have 'query_vector' property")
    }

    vector := make([]float32, len(queryVector))
    for i, v := range queryVector {
        if f, ok := v.(float64); ok {
            vector[i] = float32(f)
        } else {
            return nil, fmt.Errorf("vector query values must be numbers")
        }
    }

    k := 10
    if kValue, exists := clauseMap["k"]; exists {
        if kInt, ok := kValue.(float64); ok {
            k = int(kInt)
        }
    }

    return &Query{
        Type:        QueryTypeVector,
        Field:       field,
        Vector:      vector,
        K:           k,
    }, nil
}
```

#### Hybrid Query

```go
func (p *QueryParser) parseHybridQuery(clauseValue interface{}) (*Query, error) {
    clauseMap, ok := clauseValue.(map[string]interface{})
    if !ok {
        return nil, fmt.Errorf("hybrid query must be an object")
    }

    hybrid := &HybridQuery{}

    if textClause, exists := clauseMap["text"]; exists {
        textQuery, err := p.parseQueryMap(textClause.(map[string]interface{}))
        if err != nil {
            return nil, fmt.Errorf("failed to parse text clause: %w", err)
        }
        hybrid.TextQuery = textQuery
    }

    if vectorClause, exists := clauseMap["vector"]; exists {
        vectorQuery, err := p.parseQueryMap(vectorClause.(map[string]interface{}))
        if err != nil {
            return nil, fmt.Errorf("failed to parse vector clause: %w", err)
        }
        hybrid.VectorQuery = vectorQuery
    }

    if filterClause, exists := clauseMap["filter"]; exists {
        filterQuery, err := p.parseQueryMap(filterClause.(map[string]interface{}))
        if err != nil {
            return nil, fmt.Errorf("failed to parse filter clause: %w", err)
        }
        hybrid.FilterQuery = filterQuery
    }

    return &Query{
        Type:   QueryTypeHybrid,
        Hybrid: hybrid,
    }, nil
}
```

### Query Executor

```go
type QueryExecutor struct {
    datanodeClients map[string]datanode.DataNodeServiceClient
    logger          *logrus.Logger
}

func NewQueryExecutor(datanodeClients map[string]datanode.DataNodeServiceClient, logger *logrus.Logger) *QueryExecutor {
    return &QueryExecutor{
        datanodeClients: datanodeClients,
        logger:          logger,
    }
}

func (e *QueryExecutor) ExecuteSearch(ctx context.Context, query *Query, datanodes []string) (*SearchResponse, error) {
    // Serialize query
    queryBytes, err := json.Marshal(query)
    if err != nil {
        return nil, fmt.Errorf("failed to serialize query: %w", err)
    }

    // Execute query on all DataNodes
    var wg sync.WaitGroup
    resultsChan := make(chan *datanode.SearchResponse, len(datanodes))
    errorChan := make(chan error, len(datanodes))

    for _, datanode := range datanodes {
        wg.Add(1)
        go func(dn string) {
            defer wg.Done()
            
            client, exists := e.datanodeClients[dn]
            if !exists {
                errorChan <- fmt.Errorf("datanode client not found: %s", dn)
                return
            }

            resp, err := client.Search(ctx, &datanode.SearchRequest{
                Query: queryBytes,
                Size:  1000, // TODO: Make configurable
            })
            if err != nil {
                errorChan <- fmt.Errorf("failed to search datanode %s: %w", dn, err)
                return
            }

            resultsChan <- resp
        }(datanode)
    }

    wg.Wait()
    close(resultsChan)
    close(errorChan)

    // Collect results
    var allResults []*common.SearchResult
    var totalHits int32
    var maxScore float32

    for resp := range resultsChan {
        allResults = append(allResults, resp.Results...)
        totalHits += resp.TotalHits
        if resp.MaxScore > maxScore {
            maxScore = resp.MaxScore
        }
    }

    // Check for errors
    select {
    case err := <-errorChan:
        return nil, err
    default:
    }

    // Rank and merge results
    rankedResults := e.rankResults(allResults, query)

    return &SearchResponse{
        Results:  rankedResults,
        TotalHits: totalHits,
        MaxScore:  maxScore,
    }, nil
}
```

---

## Schema Management

### Schema Definition

```go
type Schema struct {
    Name      string            `json:"name"`
    Fields    map[string]Field  `json:"fields"`
    Version   int64             `json:"version"`
    CreatedAt int64             `json:"created_at"`
    UpdatedAt int64             `json:"updated_at"`
}

type Field struct {
    Type         FieldType         `json:"type"`
    Analyzer     string            `json:"analyzer,omitempty"`
    Indexed      bool              `json:"indexed"`
    Stored       bool              `json:"stored"`
    Dimensions   int32             `json:"dimensions,omitempty"`
    Similarity   VectorSimilarity  `json:"similarity,omitempty"`
    IndexMethod  VectorIndexMethod `json:"index_method,omitempty"`
}

type FieldType int32

const (
    FieldTypeUnspecified FieldType = 0
    FieldTypeText        FieldType = 1
    FieldTypeKeyword     FieldType = 2
    FieldTypeDouble       FieldType = 3
    FieldTypeInteger      FieldType = 4
    FieldTypeBoolean      FieldType = 5
    FieldTypeVector       FieldType = 6
    FieldTypeDate         FieldType = 7
)
```

### Schema Manager

```go
type SchemaManager struct {
    store metadata.Store
    cache cache.Cache
    logger *logrus.Logger
}

func NewSchemaManager(store metadata.Store, cache cache.Cache, logger *logrus.Logger) *SchemaManager {
    return &SchemaManager{
        store:  store,
        cache:  cache,
        logger: logger,
    }
}

func (sm *SchemaManager) UpdateSchema(indexName string, schema *Schema) error {
    // Validate schema
    if err := sm.validateSchema(schema); err != nil {
        return fmt.Errorf("schema validation failed: %w", err)
    }

    // Set timestamps
    now := time.Now().Unix()
    if schema.CreatedAt == 0 {
        schema.CreatedAt = now
    }
    schema.UpdatedAt = now
    schema.Version++

    // Store in metadata store
    schemaBytes, err := json.Marshal(schema)
    if err != nil {
        return fmt.Errorf("failed to serialize schema: %w", err)
    }

    if err := sm.store.PutSchema(indexName, schemaBytes); err != nil {
        return fmt.Errorf("failed to store schema: %w", err)
    }

    // Update cache
    cacheKey := fmt.Sprintf("schema:%s", indexName)
    sm.cache.Set(cacheKey, schema, 1*time.Hour)

    sm.logger.WithField("index_name", indexName).Info("Schema updated successfully")
    return nil
}

func (sm *SchemaManager) GetSchema(indexName string) (*Schema, error) {
    // Check cache first
    cacheKey := fmt.Sprintf("schema:%s", indexName)
    if cached, found := sm.cache.Get(cacheKey); found {
        return cached.(*Schema), nil
    }

    // Load from metadata store
    schemaBytes, err := sm.store.GetSchema(indexName)
    if err != nil {
        return nil, fmt.Errorf("failed to get schema: %w", err)
    }

    var schema Schema
    if err := json.Unmarshal(schemaBytes, &schema); err != nil {
        return nil, fmt.Errorf("failed to deserialize schema: %w", err)
    }

    // Update cache
    sm.cache.Set(cacheKey, &schema, 1*time.Hour)

    return &schema, nil
}

func (sm *SchemaManager) validateSchema(schema *Schema) error {
    if schema.Name == "" {
        return fmt.Errorf("schema name is required")
    }

    if len(schema.Fields) == 0 {
        return fmt.Errorf("schema must have at least one field")
    }

    for fieldName, field := range schema.Fields {
        if fieldName == "" {
            return fmt.Errorf("field name cannot be empty")
        }

        if err := sm.validateField(field); err != nil {
            return fmt.Errorf("invalid field %s: %w", fieldName, err)
        }
    }

    return nil
}

func (sm *SchemaManager) validateField(field Field) error {
    switch field.Type {
    case FieldTypeText:
        if field.Analyzer == "" {
            field.Analyzer = "standard"
        }
    case FieldTypeVector:
        if field.Dimensions <= 0 {
            return fmt.Errorf("vector field must have positive dimensions")
        }
        if field.Similarity == VectorSimilarityUnspecified {
            field.Similarity = VectorSimilarityCosine
        }
        if field.IndexMethod == VectorIndexMethodUnspecified {
            field.IndexMethod = VectorIndexMethodHNSW
        }
    }

    return nil
}
```

---

## Result Aggregation

### Result Ranking

```go
type ResultRanker struct {
    logger *logrus.Logger
}

func NewResultRanker(logger *logrus.Logger) *ResultRanker {
    return &ResultRanker{logger: logger}
}

func (r *ResultRanker) RankResults(results []*common.SearchResult, query *Query) []*common.SearchResult {
    switch query.Type {
    case QueryTypeMatch:
        return r.rankTextResults(results, query)
    case QueryTypeVector:
        return r.rankVectorResults(results, query)
    case QueryTypeHybrid:
        return r.rankHybridResults(results, query)
    default:
        return results
    }
}

func (r *ResultRanker) rankTextResults(results []*common.SearchResult, query *Query) []*common.SearchResult {
    // Sort by score (descending)
    sort.Slice(results, func(i, j int) bool {
        return results[i].Score > results[j].Score
    })
    return results
}

func (r *ResultRanker) rankVectorResults(results []*common.SearchResult, query *Query) []*common.SearchResult {
    // Vector results are already ranked by similarity score
    return results
}

func (r *ResultRanker) rankHybridResults(results []*common.SearchResult, query *Query) []*common.SearchResult {
    // Combine text and vector scores
    for _, result := range results {
        textScore := r.calculateTextScore(result, query.Hybrid.TextQuery)
        vectorScore := r.calculateVectorScore(result, query.Hybrid.VectorQuery)
        
        // Weighted combination (can be made configurable)
        result.Score = 0.6*textScore + 0.4*vectorScore
    }

    // Sort by combined score
    sort.Slice(results, func(i, j int) bool {
        return results[i].Score > results[j].Score
    })
    
    return results
}
```

### Result Deduplication

```go
func (r *ResultRanker) DeduplicateResults(results []*common.SearchResult) []*common.SearchResult {
    seen := make(map[string]bool)
    var deduplicated []*common.SearchResult

    for _, result := range results {
        if !seen[result.Document.Id] {
            seen[result.Document.Id] = true
            deduplicated = append(deduplicated, result)
        }
    }

    return deduplicated
}
```

---

## Error Handling

### Error Types

```go
type APIError struct {
    Code    string `json:"code"`
    Message string `json:"message"`
    Details string `json:"details,omitempty"`
}

func (e *APIError) Error() string {
    return e.Message
}

var (
    ErrInvalidRequest    = &APIError{Code: "INVALID_REQUEST", Message: "Invalid request"}
    ErrDocumentNotFound  = &APIError{Code: "DOCUMENT_NOT_FOUND", Message: "Document not found"}
    ErrIndexNotFound     = &APIError{Code: "INDEX_NOT_FOUND", Message: "Index not found"}
    ErrSchemaValidation  = &APIError{Code: "SCHEMA_VALIDATION", Message: "Schema validation failed"}
    ErrInternalError     = &APIError{Code: "INTERNAL_ERROR", Message: "Internal server error"}
)
```

### Error Middleware

```go
func ErrorMiddleware() gin.HandlerFunc {
    return func(c *gin.Context) {
        c.Next()

        if len(c.Errors) > 0 {
            err := c.Errors.Last()
            
            var apiErr *APIError
            if errors.As(err, &apiErr) {
                c.JSON(getHTTPStatus(apiErr.Code), apiErr)
            } else {
                c.JSON(http.StatusInternalServerError, gin.H{
                    "error": "Internal server error",
                })
            }
        }
    }
}

func getHTTPStatus(code string) int {
    switch code {
    case "INVALID_REQUEST":
        return http.StatusBadRequest
    case "DOCUMENT_NOT_FOUND", "INDEX_NOT_FOUND":
        return http.StatusNotFound
    case "SCHEMA_VALIDATION":
        return http.StatusBadRequest
    default:
        return http.StatusInternalServerError
    }
}
```

---

## Performance Optimization

### Caching Strategy

```go
type CacheStrategy struct {
    queryCache    cache.Cache
    schemaCache   cache.Cache
    resultCache   cache.Cache
}

func NewCacheStrategy() *CacheStrategy {
    return &CacheStrategy{
        queryCache:  cache.NewRedisCache(),
        schemaCache: cache.NewMemoryCache(),
        resultCache: cache.NewRedisCache(),
    }
}

func (cs *CacheStrategy) GetCachedResult(cacheKey string) (interface{}, bool) {
    return cs.resultCache.Get(cacheKey)
}

func (cs *CacheStrategy) SetCachedResult(cacheKey string, result interface{}, ttl time.Duration) {
    cs.resultCache.Set(cacheKey, result, ttl)
}
```

### Connection Pooling

```go
type ConnectionPool struct {
    clients map[string]datanode.DataNodeServiceClient
    mu      sync.RWMutex
}

func NewConnectionPool() *ConnectionPool {
    return &ConnectionPool{
        clients: make(map[string]datanode.DataNodeServiceClient),
    }
}

func (cp *ConnectionPool) GetClient(endpoint string) (datanode.DataNodeServiceClient, error) {
    cp.mu.RLock()
    client, exists := cp.clients[endpoint]
    cp.mu.RUnlock()

    if exists {
        return client, nil
    }

    cp.mu.Lock()
    defer cp.mu.Unlock()

    // Double-check after acquiring write lock
    if client, exists := cp.clients[endpoint]; exists {
        return client, nil
    }

    // Create new connection
    conn, err := grpc.Dial(endpoint, grpc.WithInsecure())
    if err != nil {
        return nil, fmt.Errorf("failed to connect to %s: %w", endpoint, err)
    }

    client = datanode.NewDataNodeServiceClient(conn)
    cp.clients[endpoint] = client

    return client, nil
}
```

---

## Testing Strategy

### Unit Tests

```go
func TestIndexDocument(t *testing.T) {
    // Setup
    service := mocks.NewMockCoordinatorService()
    handler := NewHandler(service, logrus.New())

    // Test data
    req := IndexDocumentRequest{
        Document: map[string]interface{}{
            "title":   "Test Document",
            "content": "This is a test document",
        },
    }

    // Mock service response
    service.On("Index", mock.Anything, mock.Anything).Return(&coordinator.IndexResponse{
        DocumentId: "doc1",
        Version:    1,
        Result:     "created",
    }, nil)

    // Execute
    w := httptest.NewRecorder()
    c, _ := gin.CreateTestContext(w)
    c.Request = httptest.NewRequest("POST", "/api/v1/index/test/_doc", nil)
    c.Params = gin.Params{{Key: "index_name", Value: "test"}}
    c.Request.Body = io.NopCloser(strings.NewReader(jsonMarshal(req)))

    handler.IndexDocument(c)

    // Assertions
    assert.Equal(t, http.StatusCreated, w.Code)
    
    var response map[string]interface{}
    json.Unmarshal(w.Body.Bytes(), &response)
    assert.Equal(t, "doc1", response["_id"])
    assert.Equal(t, "created", response["result"])
}
```

### Integration Tests

```go
func TestSearchIntegration(t *testing.T) {
    // Start test cluster
    cluster := startTestCluster(t)
    defer cluster.Stop()

    // Index test documents
    indexDocuments(t, cluster, []Document{
        {ID: "doc1", Fields: map[string]interface{}{"title": "Test Document 1"}},
        {ID: "doc2", Fields: map[string]interface{}{"title": "Test Document 2"}},
    })

    // Search documents
    query := SearchRequest{
        Query: map[string]interface{}{
            "match": map[string]interface{}{
                "title": "Test",
            },
        },
        Size: 10,
    }

    results := searchDocuments(t, cluster, query)

    // Verify results
    assert.Len(t, results.Hits, 2)
    assert.Equal(t, int32(2), results.TotalHits)
}
```

---

## API Documentation

### OpenAPI Specification

```yaml
openapi: 3.0.0
info:
  title: NeuraFind API
  version: 1.0.0
  description: A distributed search and vector database API

paths:
  /api/v1/index/{index_name}/_doc:
    post:
      summary: Index a document
      parameters:
        - name: index_name
          in: path
          required: true
          schema:
            type: string
      requestBody:
        required: true
        content:
          application/json:
            schema:
              type: object
              properties:
                title:
                  type: string
                content:
                  type: string
                embedding:
                  type: array
                  items:
                    type: number
      responses:
        '201':
          description: Document indexed successfully
          content:
            application/json:
              schema:
                type: object
                properties:
                  _index:
                    type: string
                  _id:
                    type: string
                  _version:
                    type: integer
                  result:
                    type: string

  /api/v1/index/{index_name}/_search:
    post:
      summary: Search documents
      parameters:
        - name: index_name
          in: path
          required: true
          schema:
            type: string
      requestBody:
        required: true
        content:
          application/json:
            schema:
              type: object
              properties:
                query:
                  type: object
                size:
                  type: integer
                  default: 10
                from:
                  type: integer
                  default: 0
      responses:
        '200':
          description: Search results
          content:
            application/json:
              schema:
                type: object
                properties:
                  took:
                    type: integer
                  timed_out:
                    type: boolean
                  hits:
                    type: object
                    properties:
                      total:
                        type: object
                        properties:
                          value:
                            type: integer
                      hits:
                        type: array
                        items:
                          type: object
                          properties:
                            _index:
                              type: string
                            _id:
                              type: string
                            _score:
                              type: number
                            _source:
                              type: object
```

---

## Conclusion

The NeuraFind API implementation provides a comprehensive interface for interacting with the distributed search system. The REST API offers Elasticsearch compatibility for easy migration, while the gRPC API provides high-performance internal communication. The query processing engine supports various query types including text, vector, and hybrid queries, with intelligent result aggregation and ranking.

Key features of the API implementation:
- **REST API**: Elasticsearch-compatible endpoints
- **gRPC API**: High-performance internal communication
- **Query Processing**: Support for multiple query types
- **Schema Management**: Flexible schema definition and validation
- **Result Aggregation**: Intelligent ranking and deduplication
- **Error Handling**: Comprehensive error management
- **Performance**: Caching and connection pooling
- **Testing**: Comprehensive unit and integration tests

The API serves as the primary interface for users and applications to interact with the NeuraFind system, providing both ease of use and high performance.

