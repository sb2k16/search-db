# NeuraFind Coordinator

The Coordinator is the central orchestrator for the NeuraFind distributed search and vector database. It handles query routing, schema management, cluster coordination, and provides both REST and gRPC APIs.

## Features

- **Query Routing**: Intelligently routes documents and queries to appropriate DataNodes
- **Schema Management**: Manages index schemas and field mappings
- **Cluster Coordination**: Monitors cluster health and manages DataNode connections
- **REST API**: Elasticsearch-compatible REST API for easy integration
- **gRPC API**: High-performance gRPC interface for internal communication
- **Health Monitoring**: Built-in health checks and metrics collection
- **Configuration Management**: Flexible configuration via YAML files and environment variables

## Architecture

The Coordinator consists of several key components:

- **Service Layer**: Core business logic for document operations and cluster management
- **Schema Manager**: Handles index schemas and field configurations
- **Router**: Routes documents and queries to appropriate DataNodes
- **API Handlers**: REST and gRPC request handlers
- **Configuration**: Flexible configuration management

## Quick Start

### Prerequisites

- Go 1.21 or later
- Access to DataNode services

### Installation

1. Navigate to the coordinator directory:
   ```bash
   cd coordinator
   ```

2. Install dependencies:
   ```bash
   go mod tidy
   ```

3. Build the service:
   ```bash
   go build -o coordinator main.go
   ```

4. Run the service:
   ```bash
   ./coordinator
   ```

### Configuration

The Coordinator can be configured via:

1. **Configuration file** (`config.yaml`)
2. **Environment variables**
3. **Command-line flags** (future enhancement)

#### Configuration File

Create a `config.yaml` file in the coordinator directory:

```yaml
environment: development

rest:
  port: 8080
  host: "0.0.0.0"

grpc:
  port: 50051
  host: "0.0.0.0"

datanodes:
  endpoints:
    - "localhost:50051"
    - "localhost:50052"
  timeout: 30

logging:
  level: "info"
  format: "json"

metrics:
  enabled: true
  path: "/metrics"
```

#### Environment Variables

You can override configuration using environment variables:

```bash
export NEURFIND_ENVIRONMENT=production
export NEURFIND_REST_PORT=8080
export NEURFIND_GRPC_PORT=50051
export NEURFIND_DATANODES_ENDPOINTS=localhost:50051,localhost:50052
```

## API Reference

### REST API

The Coordinator provides an Elasticsearch-compatible REST API.

#### Health Check

```http
GET /health
```

Response:
```json
{
  "status": "healthy",
  "timestamp": 1640995200,
  "service": "coordinator",
  "version": "1.0.0"
}
```

#### Index Document

```http
POST /api/v1/index/{index_name}/_doc
Content-Type: application/json

{
  "title": "Sample Document",
  "content": "This is a sample document for indexing",
  "tags": ["sample", "test"]
}
```

Response:
```json
{
  "_index": "my_index",
  "_id": "doc123",
  "result": "created",
  "status": 201,
  "timestamp": 1640995200
}
```

#### Search Documents

```http
POST /api/v1/index/{index_name}/_search
Content-Type: application/json

{
  "query": {
    "match": {
      "content": "sample"
    }
  },
  "size": 10
}
```

Response:
```json
{
  "took": 5,
  "timed_out": false,
  "_shards": {
    "total": 1,
    "successful": 1,
    "skipped": 0,
    "failed": 0
  },
  "hits": {
    "total": {
      "value": 1,
      "relation": "eq"
    },
    "max_score": 1.0,
    "hits": [
      {
        "_index": "my_index",
        "_id": "doc123",
        "_score": 1.0,
        "_source": {
          "title": "Sample Document",
          "content": "This is a sample document for indexing",
          "tags": ["sample", "test"]
        }
      }
    ]
  }
}
```

#### Get Document

```http
GET /api/v1/index/{index_name}/_doc/{document_id}
```

Response:
```json
{
  "_index": "my_index",
  "_id": "doc123",
  "_version": 1,
  "_source": {
    "title": "Sample Document",
    "content": "This is a sample document for indexing",
    "tags": ["sample", "test"]
  },
  "found": true
}
```

#### Delete Document

```http
DELETE /api/v1/index/{index_name}/_doc/{document_id}
```

Response:
```json
{
  "_index": "my_index",
  "_id": "doc123",
  "result": "deleted",
  "status": 200,
  "timestamp": 1640995200
}
```

#### Bulk Index

```http
POST /api/v1/_bulk
Content-Type: application/json

[
  {
    "index": "my_index",
    "id": "doc1",
    "title": "Document 1",
    "content": "Content 1"
  },
  {
    "index": "my_index",
    "id": "doc2",
    "title": "Document 2",
    "content": "Content 2"
  }
]
```

#### Get Schema

```http
GET /api/v1/index/{index_name}/_schema
```

Response:
```json
{
  "name": "my_index",
  "fields": {
    "_id": {
      "type": "keyword",
      "indexed": true,
      "stored": true
    },
    "_timestamp": {
      "type": "date",
      "indexed": true,
      "stored": true
    },
    "title": {
      "type": "text",
      "analyzer": "standard",
      "indexed": true,
      "stored": true
    }
  },
  "settings": {},
  "created_at": 1640995200,
  "updated_at": 1640995200
}
```

#### Update Schema

```http
PUT /api/v1/index/{index_name}/_schema
Content-Type: application/json

{
  "fields": {
    "title": {
      "type": "text",
      "analyzer": "standard",
      "indexed": true,
      "stored": true
    },
    "vector_field": {
      "type": "vector",
      "vector_dim": 768,
      "indexed": true,
      "stored": true
    }
  }
}
```

#### Cluster Health

```http
GET /api/v1/_cluster/health
```

Response:
```json
{
  "status": "green",
  "healthy_nodes": 2,
  "total_nodes": 2,
  "timestamp": 1640995200
}
```

#### Get Nodes

```http
GET /api/v1/_cluster/nodes
```

Response:
```json
{
  "nodes": [
    {
      "endpoint": "localhost:50051",
      "healthy": true,
      "last_seen": 1640995200,
      "type": "datanode"
    },
    {
      "endpoint": "localhost:50052",
      "healthy": true,
      "last_seen": 1640995200,
      "type": "datanode"
    }
  ],
  "timestamp": 1640995200
}
```

#### Metrics

```http
GET /metrics
```

Response:
```json
{
  "coordinator": {
    "uptime": 1640995200,
    "requests": 1000,
    "errors": 5,
    "datanodes": 2
  },
  "timestamp": 1640995200
}
```

### gRPC API

The Coordinator also provides a gRPC API for high-performance internal communication. The gRPC interface is defined in the proto files and supports:

- Document operations (index, search, get, delete)
- Schema management
- Cluster operations
- Health checks

## Schema Management

The Coordinator supports flexible schema management with the following field types:

- **text**: Full-text search with analyzers
- **keyword**: Exact match fields
- **integer/long**: Numeric fields
- **float/double**: Floating-point fields
- **boolean**: Boolean fields
- **date**: Date/time fields
- **vector**: Vector fields for similarity search
- **nested**: Nested object fields
- **object**: Object fields

### Field Configuration

Each field can be configured with:

- **type**: Field type (required)
- **analyzer**: Text analyzer (for text fields)
- **indexed**: Whether the field is indexed (default: true)
- **stored**: Whether the field is stored (default: true)
- **vector_dim**: Vector dimension (for vector fields)
- **properties**: Additional field properties

### Example Schema

```json
{
  "fields": {
    "_id": {
      "type": "keyword",
      "indexed": true,
      "stored": true
    },
    "_timestamp": {
      "type": "date",
      "indexed": true,
      "stored": true
    },
    "title": {
      "type": "text",
      "analyzer": "standard",
      "indexed": true,
      "stored": true
    },
    "content": {
      "type": "text",
      "analyzer": "standard",
      "indexed": true,
      "stored": true
    },
    "tags": {
      "type": "keyword",
      "indexed": true,
      "stored": true
    },
    "embedding": {
      "type": "vector",
      "vector_dim": 768,
      "indexed": true,
      "stored": true
    },
    "metadata": {
      "type": "object",
      "indexed": false,
      "stored": true
    }
  }
}
```

## Routing

The Coordinator uses intelligent routing to distribute documents and queries across DataNodes:

### Document Routing

- **Hash-based**: Documents are routed based on hash of index name and document ID
- **Round-robin**: Documents are distributed in round-robin fashion
- **Random**: Documents are distributed randomly

### Search Routing

- **Distributed**: Queries are sent to all DataNodes for distributed search
- **Routed**: Queries can be routed to specific DataNodes using routing values

## Monitoring

### Health Checks

The Coordinator provides comprehensive health monitoring:

- **Service Health**: Basic service health check
- **Cluster Health**: Overall cluster health status
- **DataNode Health**: Individual DataNode health monitoring

### Metrics

The Coordinator collects various metrics:

- **Request Count**: Number of requests processed
- **Error Count**: Number of errors encountered
- **Response Times**: Request response times
- **DataNode Status**: Health status of connected DataNodes

## Development

### Building

```bash
go build -o coordinator main.go
```

### Testing

```bash
go test ./...
```

### Running in Development

```bash
go run main.go
```

### Logging

The Coordinator uses structured logging with the following levels:

- **debug**: Detailed debug information
- **info**: General information
- **warn**: Warning messages
- **error**: Error messages
- **fatal**: Fatal errors (service will exit)

Log format can be configured as JSON or text.

## Deployment

### Docker

```dockerfile
FROM golang:1.21-alpine AS builder
WORKDIR /app
COPY . .
RUN go mod download
RUN go build -o coordinator main.go

FROM alpine:latest
RUN apk --no-cache add ca-certificates
WORKDIR /root/
COPY --from=builder /app/coordinator .
COPY --from=builder /app/config.yaml .
CMD ["./coordinator"]
```

### Kubernetes

The Coordinator can be deployed to Kubernetes using the provided manifests in the `k8s/` directory.

## Troubleshooting

### Common Issues

1. **DataNode Connection Failed**
   - Check DataNode endpoints in configuration
   - Verify DataNode services are running
   - Check network connectivity

2. **Schema Validation Errors**
   - Verify field types are supported
   - Check field configuration syntax
   - Ensure required fields are present

3. **Routing Issues**
   - Verify DataNodes are healthy
   - Check routing configuration
   - Monitor cluster health

### Logs

Check the application logs for detailed error information:

```bash
tail -f coordinator.log
```

### Health Checks

Monitor the health endpoints:

```bash
curl http://localhost:8080/health
curl http://localhost:8080/api/v1/_cluster/health
```

## Contributing

1. Fork the repository
2. Create a feature branch
3. Make your changes
4. Add tests
5. Submit a pull request

## License

This project is licensed under the MIT License - see the LICENSE file for details. 