package common

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"neurfind/proto/common"
)

// Field represents a document field definition
type Field struct {
	Name        string              `json:"name" yaml:"name"`
	Type        common.FieldType    `json:"type" yaml:"type"`
	Analyzer    string              `json:"analyzer,omitempty" yaml:"analyzer,omitempty"`
	Indexed     bool                `json:"indexed" yaml:"indexed"`
	Stored      bool                `json:"stored" yaml:"stored"`
	Dimensions  int32               `json:"dimensions,omitempty" yaml:"dimensions,omitempty"`
	Similarity  common.VectorSimilarity `json:"similarity,omitempty" yaml:"similarity,omitempty"`
	IndexMethod common.VectorIndexMethod `json:"index_method,omitempty" yaml:"index_method,omitempty"`
}

// Schema represents a document schema
type Schema struct {
	Name      string   `json:"name" yaml:"name"`
	Fields    []Field  `json:"fields" yaml:"fields"`
	Version   int64    `json:"version" yaml:"version"`
	CreatedAt int64    `json:"created_at" yaml:"created_at"`
	UpdatedAt int64    `json:"updated_at" yaml:"updated_at"`
}

// Document represents a document instance
type Document struct {
	ID        string                 `json:"id"`
	Fields    map[string]interface{} `json:"fields"`
	Timestamp int64                  `json:"timestamp"`
	Version   int64                  `json:"version"`
}

// SchemaValidator validates documents against schemas
type SchemaValidator struct {
	schema *Schema
}

// NewSchemaValidator creates a new schema validator
func NewSchemaValidator(schema *Schema) *SchemaValidator {
	return &SchemaValidator{schema: schema}
}

// ValidateDocument validates a document against the schema
func (sv *SchemaValidator) ValidateDocument(doc *Document) error {
	if doc == nil {
		return fmt.Errorf("document cannot be nil")
	}

	if doc.ID == "" {
		return fmt.Errorf("document ID cannot be empty")
	}

	// Create a map of field definitions for quick lookup
	fieldDefs := make(map[string]*Field)
	for i := range sv.schema.Fields {
		fieldDefs[sv.schema.Fields[i].Name] = &sv.schema.Fields[i]
	}

	// Validate each field in the document
	for fieldName, fieldValue := range doc.Fields {
		fieldDef, exists := fieldDefs[fieldName]
		if !exists {
			return fmt.Errorf("field '%s' is not defined in schema", fieldName)
		}

		if err := sv.validateField(fieldDef, fieldValue); err != nil {
			return fmt.Errorf("field '%s': %w", fieldName, err)
		}
	}

	// Check for required fields (all indexed fields are required for now)
	for _, fieldDef := range sv.schema.Fields {
		if fieldDef.Indexed {
			if _, exists := doc.Fields[fieldDef.Name]; !exists {
				return fmt.Errorf("required indexed field '%s' is missing", fieldDef.Name)
			}
		}
	}

	return nil
}

// validateField validates a single field value against its definition
func (sv *SchemaValidator) validateField(fieldDef *Field, value interface{}) error {
	switch fieldDef.Type {
	case common.FieldType_TEXT:
		return sv.validateTextField(fieldDef, value)
	case common.FieldType_KEYWORD:
		return sv.validateKeywordField(fieldDef, value)
	case common.FieldType_DOUBLE:
		return sv.validateDoubleField(fieldDef, value)
	case common.FieldType_INTEGER:
		return sv.validateIntegerField(fieldDef, value)
	case common.FieldType_BOOLEAN:
		return sv.validateBooleanField(fieldDef, value)
	case common.FieldType_VECTOR:
		return sv.validateVectorField(fieldDef, value)
	case common.FieldType_DATE:
		return sv.validateDateField(fieldDef, value)
	default:
		return fmt.Errorf("unsupported field type: %v", fieldDef.Type)
	}
}

func (sv *SchemaValidator) validateTextField(fieldDef *Field, value interface{}) error {
	if str, ok := value.(string); ok {
		if len(str) == 0 {
			return fmt.Errorf("text field cannot be empty")
		}
		return nil
	}
	return fmt.Errorf("text field must be a string, got %T", value)
}

func (sv *SchemaValidator) validateKeywordField(fieldDef *Field, value interface{}) error {
	if str, ok := value.(string); ok {
		if len(str) == 0 {
			return fmt.Errorf("keyword field cannot be empty")
		}
		return nil
	}
	return fmt.Errorf("keyword field must be a string, got %T", value)
}

func (sv *SchemaValidator) validateDoubleField(fieldDef *Field, value interface{}) error {
	switch v := value.(type) {
	case float64:
		return nil
	case float32:
		return nil
	case int:
		return nil
	case int64:
		return nil
	default:
		return fmt.Errorf("double field must be a number, got %T", value)
	}
}

func (sv *SchemaValidator) validateIntegerField(fieldDef *Field, value interface{}) error {
	switch v := value.(type) {
	case int:
		return nil
	case int64:
		return nil
	case int32:
		return nil
	default:
		return fmt.Errorf("integer field must be an integer, got %T", value)
	}
}

func (sv *SchemaValidator) validateBooleanField(fieldDef *Field, value interface{}) error {
	if _, ok := value.(bool); ok {
		return nil
	}
	return fmt.Errorf("boolean field must be a boolean, got %T", value)
}

func (sv *SchemaValidator) validateVectorField(fieldDef *Field, value interface{}) error {
	if fieldDef.Dimensions <= 0 {
		return fmt.Errorf("vector field must have positive dimensions")
	}

	switch v := value.(type) {
	case []float64:
		if len(v) != int(fieldDef.Dimensions) {
			return fmt.Errorf("vector dimensions mismatch: expected %d, got %d", fieldDef.Dimensions, len(v))
		}
		return nil
	case []float32:
		if len(v) != int(fieldDef.Dimensions) {
			return fmt.Errorf("vector dimensions mismatch: expected %d, got %d", fieldDef.Dimensions, len(v))
		}
		return nil
	default:
		return fmt.Errorf("vector field must be a slice of numbers, got %T", value)
	}
}

func (sv *SchemaValidator) validateDateField(fieldDef *Field, value interface{}) error {
	switch v := value.(type) {
	case string:
		// Try to parse as RFC3339
		if _, err := time.Parse(time.RFC3339, v); err != nil {
			return fmt.Errorf("date field must be a valid RFC3339 timestamp")
		}
		return nil
	case int64:
		// Unix timestamp
		return nil
	default:
		return fmt.Errorf("date field must be a string (RFC3339) or int64 (Unix timestamp), got %T", value)
	}
}

// ParseSchemaFromYAML parses a schema from YAML
func ParseSchemaFromYAML(data []byte) (*Schema, error) {
	var schema Schema
	if err := json.Unmarshal(data, &schema); err != nil {
		return nil, fmt.Errorf("failed to parse schema YAML: %w", err)
	}

	if err := validateSchema(&schema); err != nil {
		return nil, fmt.Errorf("invalid schema: %w", err)
	}

	// Set timestamps if not provided
	if schema.CreatedAt == 0 {
		schema.CreatedAt = time.Now().Unix()
	}
	if schema.UpdatedAt == 0 {
		schema.UpdatedAt = time.Now().Unix()
	}

	return &schema, nil
}

// ParseSchemaFromJSON parses a schema from JSON
func ParseSchemaFromJSON(data []byte) (*Schema, error) {
	var schema Schema
	if err := json.Unmarshal(data, &schema); err != nil {
		return nil, fmt.Errorf("failed to parse schema JSON: %w", err)
	}

	if err := validateSchema(&schema); err != nil {
		return nil, fmt.Errorf("invalid schema: %w", err)
	}

	// Set timestamps if not provided
	if schema.CreatedAt == 0 {
		schema.CreatedAt = time.Now().Unix()
	}
	if schema.UpdatedAt == 0 {
		schema.UpdatedAt = time.Now().Unix()
	}

	return &schema, nil
}

// validateSchema validates the schema structure
func validateSchema(schema *Schema) error {
	if schema.Name == "" {
		return fmt.Errorf("schema name cannot be empty")
	}

	if len(schema.Fields) == 0 {
		return fmt.Errorf("schema must have at least one field")
	}

	// Check for duplicate field names
	fieldNames := make(map[string]bool)
	for _, field := range schema.Fields {
		if field.Name == "" {
			return fmt.Errorf("field name cannot be empty")
		}

		if fieldNames[field.Name] {
			return fmt.Errorf("duplicate field name: %s", field.Name)
		}
		fieldNames[field.Name] = true

		// Validate field-specific requirements
		if err := validateFieldDefinition(&field); err != nil {
			return fmt.Errorf("field '%s': %w", field.Name, err)
		}
	}

	return nil
}

// validateFieldDefinition validates a field definition
func validateFieldDefinition(field *Field) error {
	switch field.Type {
	case common.FieldType_TEXT:
		if field.Analyzer == "" {
			field.Analyzer = "standard"
		}
	case common.FieldType_VECTOR:
		if field.Dimensions <= 0 {
			return fmt.Errorf("vector field must have positive dimensions")
		}
		if field.Similarity == common.VectorSimilarity_VECTOR_SIMILARITY_UNSPECIFIED {
			field.Similarity = common.VectorSimilarity_VECTOR_SIMILARITY_COSINE
		}
		if field.IndexMethod == common.VectorIndexMethod_VECTOR_INDEX_METHOD_UNSPECIFIED {
			field.IndexMethod = common.VectorIndexMethod_VECTOR_INDEX_METHOD_HNSW
		}
	}

	return nil
}

// ToProto converts a Schema to protobuf format
func (s *Schema) ToProto() *common.Schema {
	fields := make([]*common.Field, len(s.Fields))
	for i, field := range s.Fields {
		fields[i] = &common.Field{
			Name:         field.Name,
			Type:         field.Type,
			Analyzer:     field.Analyzer,
			Indexed:      field.Indexed,
			Stored:       field.Stored,
			Dimensions:   field.Dimensions,
			Similarity:   field.Similarity,
			IndexMethod:  field.IndexMethod,
		}
	}

	return &common.Schema{
		Name:      s.Name,
		Fields:    fields,
		Version:   s.Version,
		CreatedAt: s.CreatedAt,
		UpdatedAt: s.UpdatedAt,
	}
}

// FromProto creates a Schema from protobuf format
func SchemaFromProto(proto *common.Schema) *Schema {
	fields := make([]Field, len(proto.Fields))
	for i, field := range proto.Fields {
		fields[i] = Field{
			Name:         field.Name,
			Type:         field.Type,
			Analyzer:     field.Analyzer,
			Indexed:      field.Indexed,
			Stored:       field.Stored,
			Dimensions:   field.Dimensions,
			Similarity:   field.Similarity,
			IndexMethod:  field.IndexMethod,
		}
	}

	return &Schema{
		Name:      proto.Name,
		Fields:    fields,
		Version:   proto.Version,
		CreatedAt: proto.CreatedAt,
		UpdatedAt: proto.UpdatedAt,
	}
} 