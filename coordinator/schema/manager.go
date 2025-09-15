package schema

import (
	"fmt"
	"sync"
	"time"

	"github.com/sirupsen/logrus"
)

// Manager handles index schema management
type Manager struct {
	schemas map[string]*IndexSchema
	mu      sync.RWMutex
	logger  *logrus.Logger
}

// IndexSchema represents the schema for an index
type IndexSchema struct {
	Name        string                 `json:"name"`
	Fields      map[string]FieldConfig `json:"fields"`
	Settings    map[string]interface{} `json:"settings,omitempty"`
	CreatedAt   int64                  `json:"created_at"`
	UpdatedAt   int64                  `json:"updated_at"`
}

// FieldConfig represents the configuration for a field
type FieldConfig struct {
	Type        string                 `json:"type"`
	Analyzer    string                 `json:"analyzer,omitempty"`
	Indexed     bool                   `json:"indexed"`
	Stored      bool                   `json:"stored"`
	VectorDim   int                    `json:"vector_dim,omitempty"`
	Properties  map[string]interface{} `json:"properties,omitempty"`
}

// FieldType represents supported field types
type FieldType string

const (
	FieldTypeText     FieldType = "text"
	FieldTypeKeyword  FieldType = "keyword"
	FieldTypeInteger  FieldType = "integer"
	FieldTypeLong     FieldType = "long"
	FieldTypeFloat    FieldType = "float"
	FieldTypeDouble   FieldType = "double"
	FieldTypeBoolean  FieldType = "boolean"
	FieldTypeDate     FieldType = "date"
	FieldTypeVector   FieldType = "vector"
	FieldTypeNested   FieldType = "nested"
	FieldTypeObject   FieldType = "object"
)

// Analyzer represents supported analyzers
type Analyzer string

const (
	AnalyzerStandard Analyzer = "standard"
	AnalyzerSimple   Analyzer = "simple"
	AnalyzerWhitespace Analyzer = "whitespace"
	AnalyzerStop     Analyzer = "stop"
	AnalyzerKeyword  Analyzer = "keyword"
)

// NewManager creates a new schema manager
func NewManager(logger *logrus.Logger) *Manager {
	return &Manager{
		schemas: make(map[string]*IndexSchema),
		logger:  logger,
	}
}

// EnsureIndex ensures an index exists, creating it if necessary
func (m *Manager) EnsureIndex(indexName string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.schemas[indexName]; exists {
		return nil
	}

	// Create default schema
	schema := &IndexSchema{
		Name:      indexName,
		Fields:    make(map[string]FieldConfig),
		Settings:  make(map[string]interface{}),
		CreatedAt: getCurrentTimestamp(),
		UpdatedAt: getCurrentTimestamp(),
	}

	// Add default fields
	schema.Fields["_id"] = FieldConfig{
		Type:    string(FieldTypeKeyword),
		Indexed: true,
		Stored:  true,
	}

	schema.Fields["_timestamp"] = FieldConfig{
		Type:    string(FieldTypeDate),
		Indexed: true,
		Stored:  true,
	}

	m.schemas[indexName] = schema
	m.logger.WithField("index", indexName).Info("Created new index schema")

	return nil
}

// IndexExists checks if an index exists
func (m *Manager) IndexExists(indexName string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()

	_, exists := m.schemas[indexName]
	return exists
}

// GetSchema returns the schema for an index
func (m *Manager) GetSchema(indexName string) (map[string]interface{}, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	schema, exists := m.schemas[indexName]
	if !exists {
		return nil, fmt.Errorf("index %s does not exist", indexName)
	}

	// Convert to map for JSON serialization
	schemaMap := map[string]interface{}{
		"name":       schema.Name,
		"fields":     schema.Fields,
		"settings":   schema.Settings,
		"created_at": schema.CreatedAt,
		"updated_at": schema.UpdatedAt,
	}

	return schemaMap, nil
}

// UpdateSchema updates the schema for an index
func (m *Manager) UpdateSchema(indexName string, newSchema map[string]interface{}) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Ensure index exists
	if _, exists := m.schemas[indexName]; !exists {
		return fmt.Errorf("index %s does not exist", indexName)
	}

	// Parse new schema
	schema, err := m.parseSchema(indexName, newSchema)
	if err != nil {
		return fmt.Errorf("failed to parse schema: %w", err)
	}

	// Validate schema
	if err := m.validateSchema(schema); err != nil {
		return fmt.Errorf("invalid schema: %w", err)
	}

	// Update schema
	schema.UpdatedAt = getCurrentTimestamp()
	m.schemas[indexName] = schema

	m.logger.WithField("index", indexName).Info("Updated index schema")

	return nil
}

// AddField adds a field to an index schema
func (m *Manager) AddField(indexName string, fieldName string, fieldConfig FieldConfig) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	schema, exists := m.schemas[indexName]
	if !exists {
		return fmt.Errorf("index %s does not exist", indexName)
	}

	// Validate field configuration
	if err := m.validateFieldConfig(fieldConfig); err != nil {
		return fmt.Errorf("invalid field configuration: %w", err)
	}

	// Add field
	schema.Fields[fieldName] = fieldConfig
	schema.UpdatedAt = getCurrentTimestamp()

	m.logger.WithFields(logrus.Fields{
		"index": indexName,
		"field": fieldName,
		"type":  fieldConfig.Type,
	}).Info("Added field to index schema")

	return nil
}

// RemoveField removes a field from an index schema
func (m *Manager) RemoveField(indexName string, fieldName string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	schema, exists := m.schemas[indexName]
	if !exists {
		return fmt.Errorf("index %s does not exist", indexName)
	}

	// Check if field exists
	if _, exists := schema.Fields[fieldName]; !exists {
		return fmt.Errorf("field %s does not exist in index %s", fieldName, indexName)
	}

	// Prevent removal of system fields
	if fieldName == "_id" || fieldName == "_timestamp" {
		return fmt.Errorf("cannot remove system field %s", fieldName)
	}

	// Remove field
	delete(schema.Fields, fieldName)
	schema.UpdatedAt = getCurrentTimestamp()

	m.logger.WithFields(logrus.Fields{
		"index": indexName,
		"field": fieldName,
	}).Info("Removed field from index schema")

	return nil
}

// GetFieldConfig returns the configuration for a specific field
func (m *Manager) GetFieldConfig(indexName string, fieldName string) (*FieldConfig, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	schema, exists := m.schemas[indexName]
	if !exists {
		return nil, fmt.Errorf("index %s does not exist", indexName)
	}

	fieldConfig, exists := schema.Fields[fieldName]
	if !exists {
		return nil, fmt.Errorf("field %s does not exist in index %s", fieldName, indexName)
	}

	return &fieldConfig, nil
}

// ListIndexes returns a list of all indexes
func (m *Manager) ListIndexes() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var indexes []string
	for indexName := range m.schemas {
		indexes = append(indexes, indexName)
	}

	return indexes
}

// DeleteIndex deletes an index schema
func (m *Manager) DeleteIndex(indexName string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.schemas[indexName]; !exists {
		return fmt.Errorf("index %s does not exist", indexName)
	}

	delete(m.schemas, indexName)
	m.logger.WithField("index", indexName).Info("Deleted index schema")

	return nil
}

// parseSchema parses a schema from a map
func (m *Manager) parseSchema(indexName string, schemaMap map[string]interface{}) (*IndexSchema, error) {
	schema := &IndexSchema{
		Name:      indexName,
		Fields:    make(map[string]FieldConfig),
		Settings:  make(map[string]interface{}),
		CreatedAt: getCurrentTimestamp(),
		UpdatedAt: getCurrentTimestamp(),
	}

	// Parse fields
	if fields, ok := schemaMap["fields"].(map[string]interface{}); ok {
		for fieldName, fieldData := range fields {
			fieldConfig, err := m.parseFieldConfig(fieldData)
			if err != nil {
				return nil, fmt.Errorf("failed to parse field %s: %w", fieldName, err)
			}
			schema.Fields[fieldName] = fieldConfig
		}
	}

	// Parse settings
	if settings, ok := schemaMap["settings"].(map[string]interface{}); ok {
		schema.Settings = settings
	}

	return schema, nil
}

// parseFieldConfig parses a field configuration from interface{}
func (m *Manager) parseFieldConfig(fieldData interface{}) (FieldConfig, error) {
	fieldConfig := FieldConfig{
		Indexed:    true, // Default to indexed
		Stored:     true, // Default to stored
		Properties: make(map[string]interface{}),
	}

	switch v := fieldData.(type) {
	case string:
		// Simple string type
		fieldConfig.Type = v
	case map[string]interface{}:
		// Complex field configuration
		if fieldType, ok := v["type"].(string); ok {
			fieldConfig.Type = fieldType
		} else {
			return fieldConfig, fmt.Errorf("field type is required")
		}

		if analyzer, ok := v["analyzer"].(string); ok {
			fieldConfig.Analyzer = analyzer
		}

		if indexed, ok := v["indexed"].(bool); ok {
			fieldConfig.Indexed = indexed
		}

		if stored, ok := v["stored"].(bool); ok {
			fieldConfig.Stored = stored
		}

		if vectorDim, ok := v["vector_dim"].(float64); ok {
			fieldConfig.VectorDim = int(vectorDim)
		}

		if properties, ok := v["properties"].(map[string]interface{}); ok {
			fieldConfig.Properties = properties
		}
	default:
		return fieldConfig, fmt.Errorf("invalid field configuration type")
	}

	return fieldConfig, nil
}

// validateSchema validates a schema
func (m *Manager) validateSchema(schema *IndexSchema) error {
	// Validate required fields
	if schema.Name == "" {
		return fmt.Errorf("index name is required")
	}

	// Validate fields
	for fieldName, fieldConfig := range schema.Fields {
		if err := m.validateFieldConfig(fieldConfig); err != nil {
			return fmt.Errorf("invalid field %s: %w", fieldName, err)
		}
	}

	return nil
}

// validateFieldConfig validates a field configuration
func (m *Manager) validateFieldConfig(fieldConfig FieldConfig) error {
	// Validate field type
	validTypes := []string{
		string(FieldTypeText), string(FieldTypeKeyword), string(FieldTypeInteger),
		string(FieldTypeLong), string(FieldTypeFloat), string(FieldTypeDouble),
		string(FieldTypeBoolean), string(FieldTypeDate), string(FieldTypeVector),
		string(FieldTypeNested), string(FieldTypeObject),
	}

	valid := false
	for _, validType := range validTypes {
		if fieldConfig.Type == validType {
			valid = true
			break
		}
	}

	if !valid {
		return fmt.Errorf("invalid field type: %s", fieldConfig.Type)
	}

	// Validate analyzer if specified
	if fieldConfig.Analyzer != "" {
		validAnalyzers := []string{
			string(AnalyzerStandard), string(AnalyzerSimple), string(AnalyzerWhitespace),
			string(AnalyzerStop), string(AnalyzerKeyword),
		}

		valid = false
		for _, validAnalyzer := range validAnalyzers {
			if fieldConfig.Analyzer == validAnalyzer {
				valid = true
				break
			}
		}

		if !valid {
			return fmt.Errorf("invalid analyzer: %s", fieldConfig.Analyzer)
		}
	}

	// Validate vector dimension for vector fields
	if fieldConfig.Type == string(FieldTypeVector) {
		if fieldConfig.VectorDim <= 0 {
			return fmt.Errorf("vector dimension must be positive")
		}
	}

	return nil
}

// getCurrentTimestamp returns the current Unix timestamp
func getCurrentTimestamp() int64 {
	return time.Now().Unix()
} 