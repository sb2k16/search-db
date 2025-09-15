# NeuraFind - Makefile
# Build automation and development tasks

.PHONY: help setup build test clean dev-start dev-stop proto-gen

# Default target
help:
	@echo "NeuraFind - Available targets:"
	@echo "  setup      - Install dependencies and setup development environment"
	@echo "  build      - Build all components"
	@echo "  test       - Run all tests"
	@echo "  clean      - Clean build artifacts"
	@echo "  dev-start  - Start local development cluster"
	@echo "  dev-stop   - Stop local development cluster"
	@echo "  proto-gen  - Generate Go/Rust code from proto files"

# Setup development environment
setup:
	@echo "Setting up NeuraFind development environment..."
	@echo "Installing Go dependencies..."
	cd coordinator && go mod init neurfind/coordinator
	cd datanode && go mod init neurfind/datanode
	cd metadata && go mod init neurfind/metadata
	cd common && go mod init neurfind/common
	@echo "Setting up Rust workspace..."
	cd storage-engine && cargo init --name neurfind-storage
	@echo "Installing protoc plugins..."
	go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
	go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest
	@echo "Setup complete!"

# Generate protocol buffer code
proto-gen:
	@echo "Generating Go/Rust code from proto files..."
	protoc --go_out=. --go_opt=paths=source_relative \
		--go-grpc_out=. --go-grpc_opt=paths=source_relative \
		proto/*.proto
	@echo "Proto generation complete!"

# Build all components
build: proto-gen
	@echo "Building NeuraFind components..."
	@echo "Building Coordinator..."
	cd coordinator && go build -o ../bin/coordinator .
	@echo "Building DataNode..."
	cd datanode && go build -o ../bin/datanode .
	@echo "Building Storage Engine..."
	cd storage-engine && cargo build --release
	@echo "Build complete!"

# Run tests
test:
	@echo "Running tests..."
	cd coordinator && go test ./...
	cd datanode && go test ./...
	cd metadata && go test ./...
	cd common && go test ./...
	cd storage-engine && cargo test
	@echo "Tests complete!"

# Clean build artifacts
clean:
	@echo "Cleaning build artifacts..."
	rm -rf bin/
	cd storage-engine && cargo clean
	@echo "Clean complete!"

# Start local development cluster
dev-start:
	@echo "Starting local development cluster..."
	@echo "Starting etcd..."
	docker run -d --name neurfind-etcd \
		-p 2379:2379 -p 2380:2380 \
		quay.io/coreos/etcd:v3.5.0 \
		etcd --advertise-client-urls http://0.0.0.0:2379 \
		--listen-client-urls http://0.0.0.0:2379
	@echo "Starting DataNode..."
	./bin/datanode &
	@echo "Starting Coordinator..."
	./bin/coordinator &
	@echo "Development cluster started!"

# Stop local development cluster
dev-stop:
	@echo "Stopping local development cluster..."
	pkill -f coordinator || true
	pkill -f datanode || true
	docker stop neurfind-etcd || true
	docker rm neurfind-etcd || true
	@echo "Development cluster stopped!"

# Install dependencies
deps:
	@echo "Installing Go dependencies..."
	cd coordinator && go mod tidy
	cd datanode && go mod tidy
	cd metadata && go mod tidy
	cd common && go mod tidy
	@echo "Installing Rust dependencies..."
	cd storage-engine && cargo build
	@echo "Dependencies installed!" 