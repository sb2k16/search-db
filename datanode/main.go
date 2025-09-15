package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/signal"
	"syscall"

	"neurfind/datanode/server"
	"neurfind/datanode/storage"

	"github.com/sirupsen/logrus"
	"github.com/spf13/viper"
	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"
)

func main() {
	// Initialize logging
	logrus.SetFormatter(&logrus.JSONFormatter{})
	logrus.SetLevel(logrus.InfoLevel)

	// Load configuration
	viper.SetConfigName("config")
	viper.SetConfigType("yaml")
	viper.AddConfigPath(".")
	viper.AddConfigPath("./config")
	viper.SetDefault("grpc.port", 50051)
	viper.SetDefault("storage.data_dir", "./data")
	viper.SetDefault("storage.memtable_size_limit", 64*1024*1024) // 64MB
	viper.SetDefault("storage.sstable_size_limit", 256*1024*1024) // 256MB

	if err := viper.ReadInConfig(); err != nil {
		logrus.Warnf("Failed to read config file: %v, using defaults", err)
	}

	// Initialize storage engine
	storageEngine, err := storage.NewEngine(viper.GetString("storage.data_dir"))
	if err != nil {
		logrus.Fatalf("Failed to initialize storage engine: %v", err)
	}
	defer storageEngine.Close()

	// Create gRPC server
	grpcServer := grpc.NewServer()

	// Create and register DataNode service
	dataNodeServer := server.NewDataNodeServer(storageEngine)
	proto.RegisterDataNodeServiceServer(grpcServer, dataNodeServer)

	// Enable gRPC reflection for development
	reflection.Register(grpcServer)

	// Start gRPC server
	port := viper.GetInt("grpc.port")
	lis, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		logrus.Fatalf("Failed to listen: %v", err)
	}

	logrus.Infof("DataNode server starting on port %d", port)

	// Start server in a goroutine
	go func() {
		if err := grpcServer.Serve(lis); err != nil {
			logrus.Fatalf("Failed to serve: %v", err)
		}
	}()

	// Wait for interrupt signal
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	logrus.Info("Shutting down DataNode server...")

	// Graceful shutdown
	grpcServer.GracefulStop()
	logrus.Info("DataNode server stopped")
} 