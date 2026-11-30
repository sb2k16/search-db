# NeuraFind Deployment & Operations Guide

## Table of Contents

1. [Overview](#overview)
2. [Prerequisites](#prerequisites)
3. [Local Development Setup](#local-development-setup)
4. [Docker Deployment](#docker-deployment)
5. [Kubernetes Deployment](#kubernetes-deployment)
6. [Production Configuration](#production-configuration)
7. [Monitoring and Observability](#monitoring-and-observability)
8. [Backup and Recovery](#backup-and-recovery)
9. [Scaling and Performance Tuning](#scaling-and-performance-tuning)
10. [Troubleshooting](#troubleshooting)
11. [Security Considerations](#security-considerations)
12. [Maintenance Procedures](#maintenance-procedures)

---

## Overview

This guide covers the complete deployment and operations lifecycle for NeuraFind, from local development to production environments. It includes configuration, monitoring, scaling, and maintenance procedures.

### Deployment Architecture

```mermaid
graph TB
    LB[Load Balancer] --> Coordinator1[Coordinator 1]
    LB --> Coordinator2[Coordinator 2]
    LB --> Coordinator3[Coordinator 3]
    
    Coordinator1 --> etcd[etcd Cluster]
    Coordinator2 --> etcd
    Coordinator3 --> etcd
    
    Coordinator1 --> DataNode1[DataNode 1]
    Coordinator1 --> DataNode2[DataNode 2]
    Coordinator1 --> DataNode3[DataNode 3]
    
    DataNode1 --> Storage1[Storage 1]
    DataNode2 --> Storage2[Storage 2]
    DataNode3 --> Storage3[Storage 3]
    
    subgraph "Monitoring Stack"
        Prometheus[Prometheus]
        Grafana[Grafana]
        Jaeger[Jaeger]
    end
    
    Coordinator1 --> Prometheus
    DataNode1 --> Prometheus
    Prometheus --> Grafana
```

---

## Prerequisites

### System Requirements

**Minimum Requirements:**
- CPU: 2 cores
- RAM: 4GB
- Disk: 20GB SSD
- Network: 1Gbps

**Recommended Requirements:**
- CPU: 8+ cores
- RAM: 32GB+
- Disk: 500GB+ NVMe SSD
- Network: 10Gbps

### Software Dependencies

**Required:**
- Go 1.21+
- Rust 1.70+
- Protocol Buffers compiler
- Docker 20.10+
- Kubernetes 1.24+ (for K8s deployment)

**Optional:**
- etcd 3.5+ (for clustering)
- Redis 6.0+ (for caching)
- Prometheus 2.40+ (for monitoring)
- Grafana 9.0+ (for visualization)

### Environment Setup

```bash
# Install Go
curl -L https://go.dev/dl/go1.21.0.linux-amd64.tar.gz | tar -xzC /usr/local
export PATH=$PATH:/usr/local/go/bin

# Install Rust
curl --proto '=https' --tlsv1.2 -sSf https://sh.rustup.rs | sh
source ~/.cargo/env

# Install Protocol Buffers
wget https://github.com/protocolbuffers/protobuf/releases/download/v21.12/protoc-21.12-linux-x86_64.zip
unzip protoc-21.12-linux-x86_64.zip -d /usr/local

# Install Docker
curl -fsSL https://get.docker.com -o get-docker.sh
sh get-docker.sh
```

---

## Local Development Setup

### 1. Clone and Build

```bash
# Clone repository
git clone https://github.com/sb2k16/search-db.git
cd SearchDb

# Install dependencies
make setup

# Generate protocol buffers
make proto-gen

# Build all components
make build
```

### 2. Start Development Cluster

```bash
# Start etcd
docker run -d --name neurfind-etcd \
  -p 2379:2379 -p 2380:2380 \
  quay.io/coreos/etcd:v3.5.0 \
  etcd --advertise-client-urls http://0.0.0.0:2379 \
  --listen-client-urls http://0.0.0.0:2379

# Start DataNodes
./bin/datanode --config=configs/datanode.yaml &
./bin/datanode --config=configs/datanode2.yaml --port=50052 &
./bin/datanode --config=configs/datanode3.yaml --port=50053 &

# Start Coordinator
./bin/coordinator --config=configs/coordinator.yaml &
```

### 3. Verify Installation

```bash
# Check cluster health
curl http://localhost:8080/api/v1/_cluster/health

# Test document indexing
curl -X POST "http://localhost:8080/api/v1/index/test/_doc" \
  -H "Content-Type: application/json" \
  -d '{"title": "Test Document", "content": "This is a test"}'

# Test search
curl -X POST "http://localhost:8080/api/v1/index/test/_search" \
  -H "Content-Type: application/json" \
  -d '{"query": {"match": {"title": "Test"}}}'
```

---

## Docker Deployment

### 1. Build Docker Images

**Coordinator Dockerfile:**
```dockerfile
FROM golang:1.21-alpine AS builder
WORKDIR /app
COPY . .
RUN go mod download
RUN go build -o coordinator ./coordinator

FROM alpine:latest
RUN apk --no-cache add ca-certificates
WORKDIR /root/
COPY --from=builder /app/coordinator .
COPY --from=builder /app/coordinator/config.yaml .
EXPOSE 8080 50051
CMD ["./coordinator"]
```

**DataNode Dockerfile:**
```dockerfile
FROM golang:1.21-alpine AS builder
WORKDIR /app
COPY . .
RUN go mod download
RUN go build -o datanode ./datanode

FROM alpine:latest
RUN apk --no-cache add ca-certificates
WORKDIR /root/
COPY --from=builder /app/datanode .
COPY --from=builder /app/datanode/config.yaml .
EXPOSE 50051
VOLUME ["/data"]
CMD ["./datanode"]
```

**Build Images:**
```bash
# Build coordinator image
docker build -f docker/coordinator/Dockerfile -t neurfind/coordinator:latest .

# Build datanode image
docker build -f docker/datanode/Dockerfile -t neurfind/datanode:latest .

# Build storage engine image
docker build -f docker/storage-engine/Dockerfile -t neurfind/storage-engine:latest .
```

### 2. Docker Compose Setup

**docker-compose.yml:**
```yaml
version: '3.8'

services:
  etcd:
    image: quay.io/coreos/etcd:v3.5.0
    command:
      - etcd
      - --advertise-client-urls=http://0.0.0.0:2379
      - --listen-client-urls=http://0.0.0.0:2379
    ports:
      - "2379:2379"
      - "2380:2380"

  datanode1:
    image: neurfind/datanode:latest
    environment:
      - NEURFIND_GRPC_PORT=50051
      - NEURFIND_STORAGE_DATA_DIR=/data
    volumes:
      - datanode1_data:/data
    ports:
      - "50051:50051"

  datanode2:
    image: neurfind/datanode:latest
    environment:
      - NEURFIND_GRPC_PORT=50052
      - NEURFIND_STORAGE_DATA_DIR=/data
    volumes:
      - datanode2_data:/data
    ports:
      - "50052:50052"

  datanode3:
    image: neurfind/datanode:latest
    environment:
      - NEURFIND_GRPC_PORT=50053
      - NEURFIND_STORAGE_DATA_DIR=/data
    volumes:
      - datanode3_data:/data
    ports:
      - "50053:50053"

  coordinator:
    image: neurfind/coordinator:latest
    environment:
      - NEURFIND_REST_PORT=8080
      - NEURFIND_GRPC_PORT=50051
      - NEURFIND_DATANODES_ENDPOINTS=datanode1:50051,datanode2:50052,datanode3:50053
    ports:
      - "8080:8080"
      - "50051:50051"
    depends_on:
      - etcd
      - datanode1
      - datanode2
      - datanode3

volumes:
  datanode1_data:
  datanode2_data:
  datanode3_data:
```

**Start Services:**
```bash
# Start all services
docker-compose up -d

# Check status
docker-compose ps

# View logs
docker-compose logs -f coordinator
```

---

## Kubernetes Deployment

### 1. Create Namespace

```yaml
apiVersion: v1
kind: Namespace
metadata:
  name: neurfind
```

### 2. ConfigMaps

**coordinator-config.yaml:**
```yaml
apiVersion: v1
kind: ConfigMap
metadata:
  name: coordinator-config
  namespace: neurfind
data:
  config.yaml: |
    environment: production
    rest:
      port: 8080
      host: "0.0.0.0"
    grpc:
      port: 50051
      host: "0.0.0.0"
    datanodes:
      endpoints:
        - "datanode-service:50051"
      timeout: 30
    logging:
      level: "info"
      format: "json"
    metrics:
      enabled: true
      path: "/metrics"
```

**datanode-config.yaml:**
```yaml
apiVersion: v1
kind: ConfigMap
metadata:
  name: datanode-config
  namespace: neurfind
data:
  config.yaml: |
    grpc:
      port: 50051
    storage:
      data_dir: "/data"
      memtable_size_limit: 67108864
      sstable_size_limit: 268435456
    logging:
      level: "info"
      format: "json"
```

### 3. Deployments

**coordinator-deployment.yaml:**
```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: coordinator
  namespace: neurfind
spec:
  replicas: 3
  selector:
    matchLabels:
      app: coordinator
  template:
    metadata:
      labels:
        app: coordinator
    spec:
      containers:
      - name: coordinator
        image: neurfind/coordinator:latest
        ports:
        - containerPort: 8080
          name: rest
        - containerPort: 50051
          name: grpc
        env:
        - name: NEURFIND_ENVIRONMENT
          value: "production"
        volumeMounts:
        - name: config
          mountPath: /config
        resources:
          requests:
            memory: "512Mi"
            cpu: "250m"
          limits:
            memory: "2Gi"
            cpu: "1000m"
        livenessProbe:
          httpGet:
            path: /health
            port: 8080
          initialDelaySeconds: 30
          periodSeconds: 10
        readinessProbe:
          httpGet:
            path: /health
            port: 8080
          initialDelaySeconds: 5
          periodSeconds: 5
      volumes:
      - name: config
        configMap:
          name: coordinator-config
```

**datanode-deployment.yaml:**
```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: datanode
  namespace: neurfind
spec:
  replicas: 5
  selector:
    matchLabels:
      app: datanode
  template:
    metadata:
      labels:
        app: datanode
    spec:
      containers:
      - name: datanode
        image: neurfind/datanode:latest
        ports:
        - containerPort: 50051
          name: grpc
        env:
        - name: NEURFIND_GRPC_PORT
          value: "50051"
        - name: NEURFIND_STORAGE_DATA_DIR
          value: "/data"
        volumeMounts:
        - name: config
          mountPath: /config
        - name: data
          mountPath: /data
        resources:
          requests:
            memory: "1Gi"
            cpu: "500m"
          limits:
            memory: "4Gi"
            cpu: "2000m"
        livenessProbe:
          grpc:
            port: 50051
          initialDelaySeconds: 30
          periodSeconds: 10
        readinessProbe:
          grpc:
            port: 50051
          initialDelaySeconds: 5
          periodSeconds: 5
      volumes:
      - name: config
        configMap:
          name: datanode-config
      - name: data
        persistentVolumeClaim:
          claimName: datanode-pvc
```

### 4. Services

**coordinator-service.yaml:**
```yaml
apiVersion: v1
kind: Service
metadata:
  name: coordinator-service
  namespace: neurfind
spec:
  selector:
    app: coordinator
  ports:
  - name: rest
    port: 8080
    targetPort: 8080
  - name: grpc
    port: 50051
    targetPort: 50051
  type: LoadBalancer
```

**datanode-service.yaml:**
```yaml
apiVersion: v1
kind: Service
metadata:
  name: datanode-service
  namespace: neurfind
spec:
  selector:
    app: datanode
  ports:
  - name: grpc
    port: 50051
    targetPort: 50051
  clusterIP: None
```

### 5. Persistent Volumes

**datanode-pvc.yaml:**
```yaml
apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: datanode-pvc
  namespace: neurfind
spec:
  accessModes:
    - ReadWriteOnce
  resources:
    requests:
      storage: 100Gi
  storageClassName: fast-ssd
```

### 6. Deploy to Kubernetes

```bash
# Apply all manifests
kubectl apply -f k8s/

# Check deployment status
kubectl get pods -n neurfind

# Check services
kubectl get services -n neurfind

# Get external IP
kubectl get service coordinator-service -n neurfind
```

---

## Production Configuration

### 1. Environment Variables

**Coordinator:**
```bash
export NEURFIND_ENVIRONMENT=production
export NEURFIND_REST_PORT=8080
export NEURFIND_GRPC_PORT=50051
export NEURFIND_DATANODES_ENDPOINTS=datanode1:50051,datanode2:50052,datanode3:50053
export NEURFIND_ETCD_ENDPOINTS=etcd1:2379,etcd2:2379,etcd3:2379
export NEURFIND_LOG_LEVEL=info
export NEURFIND_METRICS_ENABLED=true
```

**DataNode:**
```bash
export NEURFIND_GRPC_PORT=50051
export NEURFIND_STORAGE_DATA_DIR=/data
export NEURFIND_STORAGE_MEMTABLE_SIZE_LIMIT=134217728
export NEURFIND_STORAGE_SSTABLE_SIZE_LIMIT=536870912
export NEURFIND_LOG_LEVEL=info
```

### 2. Resource Limits

**Coordinator:**
```yaml
resources:
  requests:
    memory: "1Gi"
    cpu: "500m"
  limits:
    memory: "4Gi"
    cpu: "2000m"
```

**DataNode:**
```yaml
resources:
  requests:
    memory: "2Gi"
    cpu: "1000m"
  limits:
    memory: "8Gi"
    cpu: "4000m"
```

### 3. Security Configuration

**TLS Configuration:**
```yaml
tls:
  enabled: true
  cert_file: "/etc/ssl/certs/coordinator.crt"
  key_file: "/etc/ssl/private/coordinator.key"
  ca_file: "/etc/ssl/certs/ca.crt"
```

**Authentication:**
```yaml
auth:
  enabled: true
  type: "jwt"
  secret: "${JWT_SECRET}"
  token_ttl: "1h"
```

---

## Monitoring and Observability

### 1. Prometheus Configuration

**prometheus.yml:**
```yaml
global:
  scrape_interval: 15s

scrape_configs:
  - job_name: 'neurfind-coordinator'
    static_configs:
      - targets: ['coordinator:8080']
    metrics_path: '/metrics'
    scrape_interval: 5s

  - job_name: 'neurfind-datanode'
    static_configs:
      - targets: ['datanode:50051']
    metrics_path: '/metrics'
    scrape_interval: 5s
```

### 2. Grafana Dashboards

**NeuraFind Overview Dashboard:**
```json
{
  "dashboard": {
    "title": "NeuraFind Overview",
    "panels": [
      {
        "title": "Request Rate",
        "type": "graph",
        "targets": [
          {
            "expr": "rate(neurfind_requests_total[5m])",
            "legendFormat": "{{instance}}"
          }
        ]
      },
      {
        "title": "Response Time",
        "type": "graph",
        "targets": [
          {
            "expr": "histogram_quantile(0.95, rate(neurfind_request_duration_seconds_bucket[5m]))",
            "legendFormat": "95th percentile"
          }
        ]
      },
      {
        "title": "Error Rate",
        "type": "graph",
        "targets": [
          {
            "expr": "rate(neurfind_errors_total[5m])",
            "legendFormat": "{{instance}}"
          }
        ]
      }
    ]
  }
}
```

### 3. Alerting Rules

**alerts.yml:**
```yaml
groups:
  - name: neurfind
    rules:
      - alert: HighErrorRate
        expr: rate(neurfind_errors_total[5m]) > 0.1
        for: 2m
        labels:
          severity: warning
        annotations:
          summary: "High error rate detected"
          description: "Error rate is {{ $value }} errors per second"

      - alert: HighResponseTime
        expr: histogram_quantile(0.95, rate(neurfind_request_duration_seconds_bucket[5m])) > 1
        for: 5m
        labels:
          severity: warning
        annotations:
          summary: "High response time detected"
          description: "95th percentile response time is {{ $value }} seconds"

      - alert: NodeDown
        expr: up{job=~"neurfind-.*"} == 0
        for: 1m
        labels:
          severity: critical
        annotations:
          summary: "Node is down"
          description: "{{ $labels.instance }} is down"
```

---

## Backup and Recovery

### 1. Backup Strategy

**Automated Backup Script:**
```bash
#!/bin/bash
# backup.sh

BACKUP_DIR="/backups/neurfind"
DATE=$(date +%Y%m%d_%H%M%S)
BACKUP_PATH="$BACKUP_DIR/backup_$DATE"

# Create backup directory
mkdir -p "$BACKUP_PATH"

# Backup etcd data
etcdctl snapshot save "$BACKUP_PATH/etcd.db" \
  --endpoints=http://etcd1:2379,http://etcd2:2379,http://etcd3:2379

# Backup DataNode data
for datanode in datanode1 datanode2 datanode3; do
  kubectl exec -n neurfind "$datanode" -- tar -czf - /data > "$BACKUP_PATH/${datanode}_data.tar.gz"
done

# Compress backup
tar -czf "$BACKUP_PATH.tar.gz" -C "$BACKUP_DIR" "backup_$DATE"
rm -rf "$BACKUP_PATH"

# Upload to S3
aws s3 cp "$BACKUP_PATH.tar.gz" s3://neurfind-backups/

# Cleanup old backups (keep 30 days)
find "$BACKUP_DIR" -name "backup_*.tar.gz" -mtime +30 -delete
```

**Cron Job:**
```bash
# Add to crontab
0 2 * * * /opt/neurfind/scripts/backup.sh
```

### 2. Recovery Procedures

**Restore from Backup:**
```bash
#!/bin/bash
# restore.sh

BACKUP_FILE="$1"
if [ -z "$BACKUP_FILE" ]; then
  echo "Usage: $0 <backup_file>"
  exit 1
fi

# Download from S3 if needed
if [[ "$BACKUP_FILE" == s3://* ]]; then
  aws s3 cp "$BACKUP_FILE" /tmp/backup.tar.gz
  BACKUP_FILE="/tmp/backup.tar.gz"
fi

# Extract backup
tar -xzf "$BACKUP_FILE" -C /tmp/

# Restore etcd
etcdctl snapshot restore /tmp/backup_*/etcd.db \
  --data-dir=/var/lib/etcd/restored \
  --name=etcd1 \
  --initial-cluster=etcd1=http://etcd1:2380,etcd2=http://etcd2:2380,etcd3=http://etcd3:2380 \
  --initial-advertise-peer-urls=http://etcd1:2380

# Restore DataNode data
for datanode in datanode1 datanode2 datanode3; do
  kubectl exec -n neurfind "$datanode" -- tar -xzf - -C / < "/tmp/backup_*/${datanode}_data.tar.gz"
done

# Restart services
kubectl rollout restart deployment/coordinator -n neurfind
kubectl rollout restart deployment/datanode -n neurfind
```

---

## Scaling and Performance Tuning

### 1. Horizontal Scaling

**Auto-scaling Configuration:**
```yaml
apiVersion: autoscaling/v2
kind: HorizontalPodAutoscaler
metadata:
  name: coordinator-hpa
  namespace: neurfind
spec:
  scaleTargetRef:
    apiVersion: apps/v1
    kind: Deployment
    name: coordinator
  minReplicas: 3
  maxReplicas: 10
  metrics:
  - type: Resource
    resource:
      name: cpu
      target:
        type: Utilization
        averageUtilization: 70
  - type: Resource
    resource:
      name: memory
      target:
        type: Utilization
        averageUtilization: 80
```

### 2. Performance Tuning

**Coordinator Tuning:**
```yaml
# config.yaml
coordinator:
  cache:
    size: 1000000
    ttl: "5m"
  connection_pool:
    max_connections: 100
    max_idle_connections: 10
    connection_timeout: "30s"
  query:
    max_concurrent_queries: 1000
    query_timeout: "30s"
```

**DataNode Tuning:**
```yaml
# config.yaml
datanode:
  storage:
    memtable_size_limit: 134217728  # 128MB
    sstable_size_limit: 536870912   # 512MB
    max_levels: 7
    bloom_filter_bits: 10
  vector_index:
    max_connections: 16
    ef_construction: 200
    ef_search: 50
```

### 3. Load Testing

**Load Test Script:**
```python
import asyncio
import aiohttp
import time
import statistics

async def load_test():
    url = "http://localhost:8080/api/v1/index/test/_search"
    payload = {
        "query": {"match": {"title": "test"}},
        "size": 10
    }
    
    async with aiohttp.ClientSession() as session:
        tasks = []
        start_time = time.time()
        
        for i in range(1000):  # 1000 concurrent requests
            task = session.post(url, json=payload)
            tasks.append(task)
        
        responses = await asyncio.gather(*tasks)
        end_time = time.time()
        
        # Calculate metrics
        duration = end_time - start_time
        rps = len(responses) / duration
        
        response_times = []
        for response in responses:
            response_times.append(response.headers.get('X-Response-Time', 0))
        
        print(f"Requests per second: {rps:.2f}")
        print(f"Average response time: {statistics.mean(response_times):.2f}ms")
        print(f"95th percentile: {statistics.quantiles(response_times, n=20)[18]:.2f}ms")

if __name__ == "__main__":
    asyncio.run(load_test())
```

---

## Troubleshooting

### 1. Common Issues

**High Memory Usage:**
```bash
# Check memory usage
kubectl top pods -n neurfind

# Check for memory leaks
kubectl exec -n neurfind coordinator-xxx -- ps aux

# Restart if needed
kubectl rollout restart deployment/coordinator -n neurfind
```

**Slow Queries:**
```bash
# Check query logs
kubectl logs -n neurfind coordinator-xxx | grep "slow query"

# Check DataNode performance
kubectl exec -n neurfind datanode-xxx -- du -sh /data

# Check disk I/O
kubectl exec -n neurfind datanode-xxx -- iostat -x 1
```

**Connection Issues:**
```bash
# Test connectivity
kubectl exec -n neurfind coordinator-xxx -- nc -zv datanode-service 50051

# Check DNS resolution
kubectl exec -n neurfind coordinator-xxx -- nslookup datanode-service

# Check service endpoints
kubectl get endpoints -n neurfind
```

### 2. Debug Commands

**Check Cluster Health:**
```bash
# REST API
curl http://localhost:8080/api/v1/_cluster/health

# gRPC (using grpcurl)
grpcurl -plaintext localhost:50051 neurfind.coordinator.CoordinatorService/GetClusterInfo
```

**Check Logs:**
```bash
# Coordinator logs
kubectl logs -n neurfind deployment/coordinator -f

# DataNode logs
kubectl logs -n neurfind deployment/datanode -f

# etcd logs
kubectl logs -n neurfind deployment/etcd -f
```

**Check Metrics:**
```bash
# Prometheus metrics
curl http://localhost:8080/metrics

# Custom metrics
curl http://localhost:8080/api/v1/_cluster/nodes
```

---

## Security Considerations

### 1. Network Security

**Network Policies:**
```yaml
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: neurfind-network-policy
  namespace: neurfind
spec:
  podSelector: {}
  policyTypes:
  - Ingress
  - Egress
  ingress:
  - from:
    - namespaceSelector:
        matchLabels:
          name: neurfind
    ports:
    - protocol: TCP
      port: 8080
    - protocol: TCP
      port: 50051
  egress:
  - to:
    - namespaceSelector:
        matchLabels:
          name: neurfind
    ports:
    - protocol: TCP
      port: 50051
    - protocol: TCP
      port: 2379
```

### 2. Authentication and Authorization

**RBAC Configuration:**
```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: Role
metadata:
  name: neurfind-role
  namespace: neurfind
rules:
- apiGroups: [""]
  resources: ["pods", "services", "configmaps"]
  verbs: ["get", "list", "watch"]
- apiGroups: ["apps"]
  resources: ["deployments"]
  verbs: ["get", "list", "watch"]
```

### 3. Data Encryption

**Encryption at Rest:**
```yaml
apiVersion: v1
kind: Secret
metadata:
  name: neurfind-encryption-key
  namespace: neurfind
type: Opaque
data:
  key: <base64-encoded-key>
```

---

## Maintenance Procedures

### 1. Rolling Updates

**Update Coordinator:**
```bash
# Update image
kubectl set image deployment/coordinator coordinator=neurfind/coordinator:v1.1.0 -n neurfind

# Check rollout status
kubectl rollout status deployment/coordinator -n neurfind

# Rollback if needed
kubectl rollout undo deployment/coordinator -n neurfind
```

**Update DataNode:**
```bash
# Update image
kubectl set image deployment/datanode datanode=neurfind/datanode:v1.1.0 -n neurfind

# Check rollout status
kubectl rollout status deployment/datanode -n neurfind
```

### 2. Database Maintenance

**Compaction:**
```bash
# Trigger compaction
curl -X POST "http://localhost:8080/api/v1/_cluster/compact"

# Check compaction status
curl "http://localhost:8080/api/v1/_cluster/status"
```

**Schema Updates:**
```bash
# Update schema
curl -X PUT "http://localhost:8080/api/v1/index/test/_schema" \
  -H "Content-Type: application/json" \
  -d '{"fields": {"title": {"type": "text", "analyzer": "standard"}}}'
```

### 3. Monitoring Maintenance

**Log Rotation:**
```yaml
apiVersion: v1
kind: ConfigMap
metadata:
  name: logrotate-config
  namespace: neurfind
data:
  logrotate.conf: |
    /var/log/neurfind/*.log {
      daily
      rotate 7
      compress
      delaycompress
      missingok
      notifempty
      create 644 root root
    }
```

---

## Conclusion

This deployment and operations guide provides comprehensive coverage of NeuraFind deployment from development to production. It includes configuration, monitoring, scaling, and maintenance procedures to ensure reliable operation in production environments.

Key aspects covered:
- **Local Development**: Easy setup for development and testing
- **Docker Deployment**: Containerized deployment with Docker Compose
- **Kubernetes Deployment**: Production-ready Kubernetes manifests
- **Monitoring**: Comprehensive observability with Prometheus and Grafana
- **Backup and Recovery**: Automated backup and recovery procedures
- **Scaling**: Horizontal and vertical scaling strategies
- **Troubleshooting**: Common issues and debugging procedures
- **Security**: Network security and access control
- **Maintenance**: Rolling updates and database maintenance

Following this guide will ensure a successful deployment and operation of the NeuraFind distributed search system.

