package query

import (
	"fmt"
	"strings"
	"time"

	"neurfind/coordinator/schema"
)

// QueryType represents the type of search query
type QueryType string

const (
	QueryTypeText   QueryType = "text"
	QueryTypeVector QueryType = "vector"
	QueryTypeHybrid QueryType = "hybrid"
	QueryTypeFilter QueryType = "filter"
)

// Query represents a parsed search query
type Query struct {
	IndexName    string                 `json:"index_name"`
	QueryType    QueryType              `json:"query_type"`
	QueryBody    map[string]interface{} `json:"query_body"`
	RoutingKey   string                 `json:"routing_key,omitempty"`
	Pagination   Pagination             `json:"pagination"`
	Sorting      []SortField            `json:"sorting,omitempty"`
	Aggregations map[string]interface{} `json:"aggregations,omitempty"`
	Timeout      time.Duration          `json:"timeout,omitempty"`
	Explain      bool                   `json:"explain,omitempty"`
}

// Pagination represents query pagination parameters
type Pagination struct {
	From  int `json:"from"`
	Size  int `json:"size"`
	Total int `json:"total,omitempty"`
}

// SortField represents a sort field configuration
type SortField struct {
	Field     string `json:"field"`
	Direction string `json:"direction"` // asc, desc
}

// Parser handles query parsing and validation
type Parser struct {
	schemaManager *schema.Manager
}

// NewParser creates a new query parser
func NewParser(schemaManager *schema.Manager) *Parser {
	return &Parser{
		schemaManager: schemaManager,
	}
}

// ParseQuery parses and validates a search query
func (p *Parser) ParseQuery(indexName string, queryBody map[string]interface{}) (*Query, error) {
	query := &Query{
		IndexName: indexName,
		QueryBody: queryBody,
		Pagination: Pagination{
			From: 0,
			Size: 10, // Default size
		},
	}

	// Extract routing key
	if routing, ok := queryBody["routing"].(string); ok {
		query.RoutingKey = routing
	}

	// Extract pagination
	if from, ok := queryBody["from"].(float64); ok {
		query.Pagination.From = int(from)
	}
	if size, ok := queryBody["size"].(float64); ok {
		query.Pagination.Size = int(size)
	}

	// Extract sorting
	if sort, ok := queryBody["sort"].([]interface{}); ok {
		query.Sorting = p.parseSorting(sort)
	}

	// Extract aggregations
	if aggs, ok := queryBody["aggs"].(map[string]interface{}); ok {
		query.Aggregations = aggs
	}

	// Extract timeout
	if timeout, ok := queryBody["timeout"].(string); ok {
		if duration, err := time.ParseDuration(timeout); err == nil {
			query.Timeout = duration
		}
	}

	// Extract explain flag
	if explain, ok := queryBody["explain"].(bool); ok {
		query.Explain = explain
	}

	// Determine query type and validate
	if err := p.determineQueryType(query); err != nil {
		return nil, fmt.Errorf("failed to determine query type: %w", err)
	}

	// Validate against schema
	if err := p.validateQuery(query); err != nil {
		return nil, fmt.Errorf("query validation failed: %w", err)
	}

	return query, nil
}

// determineQueryType determines the type of query based on its content
func (p *Parser) determineQueryType(query *Query) error {
	queryBody := query.QueryBody

	// Check for vector query
	if _, hasVector := queryBody["vector"]; hasVector {
		query.QueryType = QueryTypeVector
		return nil
	}

	// Check for hybrid query (both text and vector)
	if _, hasText := queryBody["query"]; hasText {
		if _, hasVector := queryBody["vector"]; hasVector {
			query.QueryType = QueryTypeHybrid
			return nil
		}
		query.QueryType = QueryTypeText
		return nil
	}

	// Check for filter query
	if _, hasFilter := queryBody["filter"]; hasFilter {
		query.QueryType = QueryTypeFilter
		return nil
	}

	// Default to text query if query field exists
	if _, hasQuery := queryBody["query"]; hasQuery {
		query.QueryType = QueryTypeText
		return nil
	}

	return fmt.Errorf("unable to determine query type")
}

// validateQuery validates the query against the index schema
func (p *Parser) validateQuery(query *Query) error {
	// Check if index exists
	if !p.schemaManager.IndexExists(query.IndexName) {
		return fmt.Errorf("index %s does not exist", query.IndexName)
	}

	// Validate based on query type
	switch query.QueryType {
	case QueryTypeText:
		return p.validateTextQuery(query)
	case QueryTypeVector:
		return p.validateVectorQuery(query)
	case QueryTypeHybrid:
		return p.validateHybridQuery(query)
	case QueryTypeFilter:
		return p.validateFilterQuery(query)
	default:
		return fmt.Errorf("unknown query type: %s", query.QueryType)
	}
}

// validateTextQuery validates a text search query
func (p *Parser) validateTextQuery(query *Query) error {
	queryBody := query.QueryBody
	queryField, ok := queryBody["query"].(map[string]interface{})
	if !ok {
		return fmt.Errorf("text query must contain 'query' field")
	}

	// Validate that referenced fields exist in schema
	schema, err := p.schemaManager.GetSchema(query.IndexName)
	if err != nil {
		return fmt.Errorf("failed to get schema: %w", err)
	}

	fields := schema["fields"].(map[string]interface{})
	for fieldName := range queryField {
		if fieldName == "match_all" {
			continue // match_all is always valid
		}
		if _, exists := fields[fieldName]; !exists {
			return fmt.Errorf("field %s does not exist in index %s", fieldName, query.IndexName)
		}
	}

	return nil
}

// validateVectorQuery validates a vector search query
func (p *Parser) validateVectorQuery(query *Query) error {
	queryBody := query.QueryBody
	vectorField, ok := queryBody["vector"].(map[string]interface{})
	if !ok {
		return fmt.Errorf("vector query must contain 'vector' field")
	}

	// Check for required vector fields
	fieldName, ok := vectorField["field"].(string)
	if !ok {
		return fmt.Errorf("vector query must specify 'field'")
	}

	vector, ok := vectorField["vector"].([]interface{})
	if !ok {
		return fmt.Errorf("vector query must contain 'vector' array")
	}

	// Validate field exists and is vector type
	schema, err := p.schemaManager.GetSchema(query.IndexName)
	if err != nil {
		return fmt.Errorf("failed to get schema: %w", err)
	}

	fields := schema["fields"].(map[string]interface{})
	fieldConfig, exists := fields[fieldName]
	if !exists {
		return fmt.Errorf("vector field %s does not exist in index %s", fieldName, query.IndexName)
	}

	// Check if field is vector type
	fieldMap, ok := fieldConfig.(map[string]interface{})
	if !ok {
		return fmt.Errorf("field %s configuration is invalid", fieldName)
	}

	fieldType, ok := fieldMap["type"].(string)
	if !ok || fieldType != "vector" {
		return fmt.Errorf("field %s is not a vector field", fieldName)
	}

	// Validate vector dimension
	vectorDim, ok := fieldMap["vector_dim"].(float64)
	if !ok {
		return fmt.Errorf("vector field %s must specify vector_dim", fieldName)
	}

	if len(vector) != int(vectorDim) {
		return fmt.Errorf("vector dimension mismatch: expected %d, got %d", int(vectorDim), len(vector))
	}

	return nil
}

// validateHybridQuery validates a hybrid search query
func (p *Parser) validateHybridQuery(query *Query) error {
	// Validate text part
	if err := p.validateTextQuery(query); err != nil {
		return fmt.Errorf("text part validation failed: %w", err)
	}

	// Validate vector part
	if err := p.validateVectorQuery(query); err != nil {
		return fmt.Errorf("vector part validation failed: %w", err)
	}

	return nil
}

// validateFilterQuery validates a filter query
func (p *Parser) validateFilterQuery(query *Query) error {
	queryBody := query.QueryBody
	filterField, ok := queryBody["filter"].(map[string]interface{})
	if !ok {
		return fmt.Errorf("filter query must contain 'filter' field")
	}

	// Validate that referenced fields exist in schema
	schema, err := p.schemaManager.GetSchema(query.IndexName)
	if err != nil {
		return fmt.Errorf("failed to get schema: %w", err)
	}

	fields := schema["fields"].(map[string]interface{})
	for fieldName := range filterField {
		if _, exists := fields[fieldName]; !exists {
			return fmt.Errorf("field %s does not exist in index %s", fieldName, query.IndexName)
		}
	}

	return nil
}

// parseSorting parses sorting configuration
func (p *Parser) parseSorting(sortConfig []interface{}) []SortField {
	var sorting []SortField

	for _, item := range sortConfig {
		switch v := item.(type) {
		case string:
			// Simple field name, default to ascending
			sorting = append(sorting, SortField{
				Field:     v,
				Direction: "asc",
			})
		case map[string]interface{}:
			// Complex sort configuration
			for fieldName, config := range v {
				if configMap, ok := config.(map[string]interface{}); ok {
					direction := "asc"
					if dir, ok := configMap["order"].(string); ok {
						direction = strings.ToLower(dir)
					}
					sorting = append(sorting, SortField{
						Field:     fieldName,
						Direction: direction,
					})
				} else if direction, ok := config.(string); ok {
					sorting = append(sorting, SortField{
						Field:     fieldName,
						Direction: strings.ToLower(direction),
					})
				}
			}
		}
	}

	return sorting
}

// ExtractRoutingKey extracts routing key from query
func (p *Parser) ExtractRoutingKey(query *Query) string {
	return query.RoutingKey
}

// GetShardKey generates a shard key for routing
func (p *Parser) GetShardKey(query *Query) string {
	if query.RoutingKey != "" {
		return fmt.Sprintf("%s:%s", query.IndexName, query.RoutingKey)
	}
	return query.IndexName
} 