package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"neurfind/coordinator/api"
	"neurfind/coordinator/config"
	"neurfind/coordinator/proto"
	"neurfind/coordinator/service"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"
)

func main() {
	// Initialize logging
	logrus.SetFormatter(&logrus.JSONFormatter{})
	logrus.SetLevel(logrus.InfoLevel)
	logger := logrus.New()

	// Load configuration
	cfg, err := config.Load()
	if err != nil {
		logger.Fatalf("Failed to load configuration: %v", err)
	}

	logger.WithFields(logrus.Fields{
		"rest_port": cfg.REST.Port,
		"grpc_port": cfg.GRPC.Port,
		"env":       cfg.Environment,
	}).Info("Starting NeuraFind Coordinator")

	// Initialize services
	coordinatorService := service.NewCoordinatorService(cfg, logger)

	// Start REST server
	restServer := startRESTServer(cfg, coordinatorService, logger)

	// Start gRPC server
	grpcServer := startGRPCServer(cfg, coordinatorService, logger)

	// Wait for interrupt signal
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	logger.Info("Shutting down Coordinator...")

	// Graceful shutdown
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer shutdownCancel()

	// Shutdown REST server
	if err := restServer.Shutdown(shutdownCtx); err != nil {
		logger.WithError(err).Error("Failed to shutdown REST server gracefully")
	}

	// Shutdown gRPC server
	grpcServer.GracefulStop()

	logger.Info("Coordinator stopped")
}

// startRESTServer starts the REST API server
func startRESTServer(cfg *config.Config, coordinatorService *service.CoordinatorService, logger *logrus.Logger) *http.Server {
	// Set Gin mode
	if cfg.Environment == "production" {
		gin.SetMode(gin.ReleaseMode)
	}

	// Create Gin router
	router := gin.New()
	router.Use(gin.Recovery())
	router.Use(gin.Logger())

	// Initialize REST API handlers
	apiHandler := api.NewHandler(coordinatorService, logger)

	// Setup routes
	setupRESTRoutes(router, apiHandler, cfg)

	// Create HTTP server
	server := &http.Server{
		Addr:    fmt.Sprintf(":%d", cfg.REST.Port),
		Handler: router,
	}

	// Start server in a goroutine
	go func() {
		logger.WithField("port", cfg.REST.Port).Info("Starting REST server")
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.WithError(err).Fatal("Failed to start REST server")
		}
	}()

	return server
}

// startGRPCServer starts the gRPC server
func startGRPCServer(cfg *config.Config, coordinatorService *service.CoordinatorService, logger *logrus.Logger) *grpc.Server {
	// Create gRPC server
	grpcServer := grpc.NewServer()

	// Register gRPC services
	grpcServerImpl := service.NewGRPCServer(coordinatorService)
	proto.RegisterCoordinatorServiceServer(grpcServer, grpcServerImpl)

	// Enable gRPC reflection for development
	reflection.Register(grpcServer)

	// Start gRPC server
	lis, err := net.Listen("tcp", fmt.Sprintf(":%d", cfg.GRPC.Port))
	if err != nil {
		logger.WithError(err).Fatal("Failed to listen for gRPC")
	}

	go func() {
		logger.WithField("port", cfg.GRPC.Port).Info("Starting gRPC server")
		if err := grpcServer.Serve(lis); err != nil {
			logger.WithError(err).Fatal("Failed to start gRPC server")
		}
	}()

	return grpcServer
}

// setupRESTRoutes sets up the REST API routes
func setupRESTRoutes(router *gin.Engine, handler *api.Handler, cfg *config.Config) {
	// Health check
	router.GET("/health", handler.Health)

	// API v1 routes
	v1 := router.Group("/api/v1")
	{
		// Index management
		index := v1.Group("/index")
		{
			index.POST("/:index_name", handler.CreateIndex)
			index.POST("/:index_name/_doc", handler.IndexDocument)
			index.POST("/:index_name/_search", handler.SearchDocuments)
			index.GET("/:index_name/_schema", handler.GetSchema)
			index.PUT("/:index_name/_schema", handler.UpdateSchema)
			index.DELETE("/:index_name/_doc/:document_id", handler.DeleteDocument)
			index.GET("/:index_name/_doc/:document_id", handler.GetDocument)
		}

		// Bulk operations
		v1.POST("/_bulk", handler.BulkIndex)

		// Cluster management
		cluster := v1.Group("/_cluster")
		{
			cluster.GET("/health", handler.ClusterHealth)
			cluster.GET("/nodes", handler.GetNodes)
		}
	}

	// Swagger documentation
	if cfg.Environment != "production" {
		router.GET("/swagger/*any", gin.WrapH(http.FileServer(http.Dir("./docs/swagger"))))
	}

	// Prometheus metrics
	router.GET("/metrics", handler.Metrics)
}
