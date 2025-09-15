package api

import (
	"context"
	"net/http"
	"time"

	"neurfind/coordinator/service"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
)

// Handler handles REST API requests
type Handler struct {
	coordinatorService *service.CoordinatorService
	logger            *logrus.Logger
}

// NewHandler creates a new API handler
func NewHandler(coordinatorService *service.CoordinatorService, logger *logrus.Logger) *Handler {
	return &Handler{
		coordinatorService: coordinatorService,
		logger:            logger,
	}
}

// Health handles health check requests
func (h *Handler) Health(c *gin.Context) {
	response := gin.H{
		"status":    "healthy",
		"timestamp": time.Now().Unix(),
		"service":   "coordinator",
		"version":   "1.0.0",
	}

	c.JSON(http.StatusOK, response)
}

// CreateIndex handles index creation requests
func (h *Handler) CreateIndex(c *gin.Context) {
	indexName := c.Param("index_name")

	// Parse index configuration
	var config map[string]interface{}
	if err := c.ShouldBindJSON(&config); err != nil {
		h.logger.WithError(err).Error("Failed to parse index configuration")
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Invalid index configuration",
		})
		return
	}

	// Create index
	err := h.coordinatorService.EnsureIndex(indexName)
	if err != nil {
		h.logger.WithError(err).WithField("index", indexName).Error("Failed to create index")

		c.JSON(http.StatusInternalServerError, gin.H{
			"error": err.Error(),
		})
		return
	}

	// Update schema if provided
	if schema, ok := config["mappings"].(map[string]interface{}); ok {
		err = h.coordinatorService.UpdateSchema(indexName, schema)
		if err != nil {
			h.logger.WithError(err).WithField("index", indexName).Error("Failed to update schema")

			c.JSON(http.StatusBadRequest, gin.H{
				"error": err.Error(),
			})
			return
		}
	}

	response := gin.H{
		"acknowledged": true,
		"index":        indexName,
		"shards_acknowledged": true,
		"timestamp":    time.Now().Unix(),
	}

	c.JSON(http.StatusOK, response)
}

// IndexDocument handles document indexing requests
func (h *Handler) IndexDocument(c *gin.Context) {
	indexName := c.Param("index_name")
	documentID := c.Param("document_id")

	// Parse request body
	var document map[string]interface{}
	if err := c.ShouldBindJSON(&document); err != nil {
		h.logger.WithError(err).Error("Failed to parse request body")
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Invalid request body",
		})
		return
	}

	// Add document ID to document if not present
	if documentID != "" {
		document["_id"] = documentID
	}

	// Index document
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	err := h.coordinatorService.IndexDocument(ctx, indexName, documentID, document)
	if err != nil {
		h.logger.WithError(err).WithFields(logrus.Fields{
			"index":      indexName,
			"document_id": documentID,
		}).Error("Failed to index document")

		c.JSON(http.StatusInternalServerError, gin.H{
			"error": err.Error(),
		})
		return
	}

	response := gin.H{
		"_index":   indexName,
		"_id":      documentID,
		"result":   "created",
		"status":   201,
		"timestamp": time.Now().Unix(),
	}

	c.JSON(http.StatusCreated, response)
}

// SearchDocuments handles search requests
func (h *Handler) SearchDocuments(c *gin.Context) {
	indexName := c.Param("index_name")

	// Parse search query
	var query map[string]interface{}
	if err := c.ShouldBindJSON(&query); err != nil {
		h.logger.WithError(err).Error("Failed to parse search query")
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Invalid search query",
		})
		return
	}

	// Search documents
	ctx, cancel := context.WithTimeout(c.Request.Context(), 60*time.Second)
	defer cancel()

	results, err := h.coordinatorService.SearchDocuments(ctx, indexName, query)
	if err != nil {
		h.logger.WithError(err).WithField("index", indexName).Error("Failed to search documents")

		c.JSON(http.StatusInternalServerError, gin.H{
			"error": err.Error(),
		})
		return
	}

	response := gin.H{
		"took":     time.Now().Unix(), // TODO: Calculate actual search time
		"timed_out": false,
		"_shards": gin.H{
			"total":      1,
			"successful": 1,
			"skipped":    0,
			"failed":     0,
		},
		"hits": gin.H{
			"total": gin.H{
				"value":    len(results),
				"relation": "eq",
			},
			"max_score": 1.0,
			"hits":      results,
		},
	}

	c.JSON(http.StatusOK, response)
}

// GetDocument handles document retrieval requests
func (h *Handler) GetDocument(c *gin.Context) {
	indexName := c.Param("index_name")
	documentID := c.Param("document_id")

	// Get document
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	document, err := h.coordinatorService.GetDocument(ctx, indexName, documentID)
	if err != nil {
		h.logger.WithError(err).WithFields(logrus.Fields{
			"index":      indexName,
			"document_id": documentID,
		}).Error("Failed to get document")

		if err.Error() == "document not found" {
			c.JSON(http.StatusNotFound, gin.H{
				"error": "Document not found",
			})
			return
		}

		c.JSON(http.StatusInternalServerError, gin.H{
			"error": err.Error(),
		})
		return
	}

	response := gin.H{
		"_index":   indexName,
		"_id":      documentID,
		"_version": 1,
		"_source":  document,
		"found":    true,
	}

	c.JSON(http.StatusOK, response)
}

// DeleteDocument handles document deletion requests
func (h *Handler) DeleteDocument(c *gin.Context) {
	indexName := c.Param("index_name")
	documentID := c.Param("document_id")

	// Delete document
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	err := h.coordinatorService.DeleteDocument(ctx, indexName, documentID)
	if err != nil {
		h.logger.WithError(err).WithFields(logrus.Fields{
			"index":      indexName,
			"document_id": documentID,
		}).Error("Failed to delete document")

		c.JSON(http.StatusInternalServerError, gin.H{
			"error": err.Error(),
		})
		return
	}

	response := gin.H{
		"_index":   indexName,
		"_id":      documentID,
		"result":   "deleted",
		"status":   200,
		"timestamp": time.Now().Unix(),
	}

	c.JSON(http.StatusOK, response)
}

// BulkIndex handles bulk indexing requests
func (h *Handler) BulkIndex(c *gin.Context) {
	// Parse bulk operations
	var operations []map[string]interface{}
	if err := c.ShouldBindJSON(&operations); err != nil {
		h.logger.WithError(err).Error("Failed to parse bulk operations")
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Invalid bulk operations",
		})
		return
	}

	// Perform bulk indexing
	ctx, cancel := context.WithTimeout(c.Request.Context(), 60*time.Second)
	defer cancel()

	err := h.coordinatorService.BulkIndex(ctx, operations)
	if err != nil {
		h.logger.WithError(err).WithField("count", len(operations)).Error("Failed to perform bulk indexing")

		c.JSON(http.StatusInternalServerError, gin.H{
			"error": err.Error(),
		})
		return
	}

	response := gin.H{
		"took":     time.Now().Unix(), // TODO: Calculate actual time
		"errors":   false,
		"items":    make([]gin.H, len(operations)),
		"timestamp": time.Now().Unix(),
	}

	// Create response items
	for i, op := range operations {
		indexName, _ := op["index"].(string)
		documentID, _ := op["id"].(string)

		response["items"].([]gin.H)[i] = gin.H{
			"index": gin.H{
				"_index":   indexName,
				"_id":      documentID,
				"status":   201,
				"result":   "created",
			},
		}
	}

	c.JSON(http.StatusOK, response)
}

// GetSchema handles schema retrieval requests
func (h *Handler) GetSchema(c *gin.Context) {
	indexName := c.Param("index_name")

	schema, err := h.coordinatorService.GetSchema(indexName)
	if err != nil {
		h.logger.WithError(err).WithField("index", indexName).Error("Failed to get schema")

		c.JSON(http.StatusNotFound, gin.H{
			"error": err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, schema)
}

// UpdateSchema handles schema update requests
func (h *Handler) UpdateSchema(c *gin.Context) {
	indexName := c.Param("index_name")

	// Parse schema
	var schema map[string]interface{}
	if err := c.ShouldBindJSON(&schema); err != nil {
		h.logger.WithError(err).Error("Failed to parse schema")
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Invalid schema",
		})
		return
	}

	// Update schema
	err := h.coordinatorService.UpdateSchema(indexName, schema)
	if err != nil {
		h.logger.WithError(err).WithField("index", indexName).Error("Failed to update schema")

		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})
		return
	}

	response := gin.H{
		"acknowledged": true,
		"index":        indexName,
		"timestamp":    time.Now().Unix(),
	}

	c.JSON(http.StatusOK, response)
}

// ClusterHealth handles cluster health check requests
func (h *Handler) ClusterHealth(c *gin.Context) {
	health := h.coordinatorService.GetClusterHealth()

	c.JSON(http.StatusOK, health)
}

// GetNodes handles node information requests
func (h *Handler) GetNodes(c *gin.Context) {
	nodes := h.coordinatorService.GetNodes()

	response := gin.H{
		"nodes":     nodes,
		"timestamp": time.Now().Unix(),
	}

	c.JSON(http.StatusOK, response)
}

// Metrics handles metrics requests
func (h *Handler) Metrics(c *gin.Context) {
	// TODO: Implement actual metrics collection
	// For now, return basic metrics
	metrics := gin.H{
		"coordinator": gin.H{
			"uptime":     time.Now().Unix(),
			"requests":   0, // TODO: Track request count
			"errors":     0, // TODO: Track error count
			"datanodes":  len(h.coordinatorService.GetHealthyDataNodes()),
		},
		"timestamp": time.Now().Unix(),
	}

	c.JSON(http.StatusOK, metrics)
}

// ErrorResponse represents a standardized error response
type ErrorResponse struct {
	Error   string `json:"error"`
	Code    int    `json:"code"`
	Message string `json:"message,omitempty"`
}

// SuccessResponse represents a standardized success response
type SuccessResponse struct {
	Success   bool        `json:"success"`
	Data      interface{} `json:"data,omitempty"`
	Timestamp int64       `json:"timestamp"`
}

// sendErrorResponse sends a standardized error response
func (h *Handler) sendErrorResponse(c *gin.Context, statusCode int, message string) {
	response := ErrorResponse{
		Error:   http.StatusText(statusCode),
		Code:    statusCode,
		Message: message,
	}

	c.JSON(statusCode, response)
}

// sendSuccessResponse sends a standardized success response
func (h *Handler) sendSuccessResponse(c *gin.Context, data interface{}) {
	response := SuccessResponse{
		Success:   true,
		Data:      data,
		Timestamp: time.Now().Unix(),
	}

	c.JSON(http.StatusOK, response)
} 