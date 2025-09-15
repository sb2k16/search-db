//! NeuraFind Storage Engine
//! 
//! A high-performance LSM-tree based storage engine with vector search capabilities.

pub mod lsm_tree;
pub mod memtable;
pub mod sstable;
pub mod vector_index;
pub mod ffi;
pub mod error;

use std::sync::Arc;
use tokio::sync::RwLock;
use tracing::{info, error};

use crate::lsm_tree::LSMTree;
use crate::error::StorageError;

/// Storage engine configuration
#[derive(Debug, Clone)]
pub struct StorageConfig {
    pub data_dir: String,
    pub memtable_size_limit: usize,
    pub sstable_size_limit: usize,
    pub max_levels: usize,
    pub bloom_filter_bits: usize,
    pub vector_index_config: VectorIndexConfig,
}

/// Vector index configuration
#[derive(Debug, Clone)]
pub struct VectorIndexConfig {
    pub dimensions: usize,
    pub max_connections: usize,
    pub ef_construction: usize,
    pub ef_search: usize,
}

impl Default for StorageConfig {
    fn default() -> Self {
        Self {
            data_dir: "./data".to_string(),
            memtable_size_limit: 64 * 1024 * 1024, // 64MB
            sstable_size_limit: 256 * 1024 * 1024, // 256MB
            max_levels: 7,
            bloom_filter_bits: 10,
            vector_index_config: VectorIndexConfig {
                dimensions: 768,
                max_connections: 16,
                ef_construction: 200,
                ef_search: 50,
            },
        }
    }
}

/// Main storage engine
pub struct StorageEngine {
    config: StorageConfig,
    lsm_tree: Arc<RwLock<LSMTree>>,
}

impl StorageEngine {
    /// Create a new storage engine
    pub async fn new(config: StorageConfig) -> Result<Self, StorageError> {
        info!("Initializing storage engine with config: {:?}", config);
        
        let lsm_tree = LSMTree::new(config.clone()).await?;
        
        Ok(Self {
            config,
            lsm_tree: Arc::new(RwLock::new(lsm_tree)),
        })
    }

    /// Write a key-value pair
    pub async fn write(&self, key: &[u8], value: &[u8]) -> Result<(), StorageError> {
        let mut tree = self.lsm_tree.write().await;
        tree.write(key, value).await
    }

    /// Read a value by key
    pub async fn read(&self, key: &[u8]) -> Result<Option<Vec<u8>>, StorageError> {
        let tree = self.lsm_tree.read().await;
        tree.read(key).await
    }

    /// Scan key-value pairs in a range
    pub async fn scan(
        &self,
        start_key: &[u8],
        end_key: &[u8],
        limit: Option<usize>,
    ) -> Result<Vec<(Vec<u8>, Vec<u8>)>, StorageError> {
        let tree = self.lsm_tree.read().await;
        tree.scan(start_key, end_key, limit).await
    }

    /// Delete a key
    pub async fn delete(&self, key: &[u8]) -> Result<(), StorageError> {
        let mut tree = self.lsm_tree.write().await;
        tree.delete(key).await
    }

    /// Create a vector index
    pub async fn create_vector_index(
        &self,
        index_name: &str,
        dimensions: usize,
    ) -> Result<(), StorageError> {
        let mut tree = self.lsm_tree.write().await;
        tree.create_vector_index(index_name, dimensions).await
    }

    /// Search vectors
    pub async fn search_vectors(
        &self,
        index_name: &str,
        query_vector: &[f32],
        k: usize,
    ) -> Result<Vec<(Vec<u8>, f32)>, StorageError> {
        let tree = self.lsm_tree.read().await;
        tree.search_vectors(index_name, query_vector, k).await
    }

    /// Add a vector to an index
    pub async fn add_vector(
        &self,
        index_name: &str,
        id: &[u8],
        vector: &[f32],
    ) -> Result<(), StorageError> {
        let mut tree = self.lsm_tree.write().await;
        tree.add_vector(index_name, id, vector).await
    }

    /// Compact the storage
    pub async fn compact(&self) -> Result<(), StorageError> {
        let mut tree = self.lsm_tree.write().await;
        tree.compact().await
    }

    /// Get storage statistics
    pub async fn get_stats(&self) -> Result<StorageStats, StorageError> {
        let tree = self.lsm_tree.read().await;
        tree.get_stats().await
    }

    /// Create a snapshot
    pub async fn create_snapshot(&self, snapshot_path: &str) -> Result<(), StorageError> {
        let tree = self.lsm_tree.read().await;
        tree.create_snapshot(snapshot_path).await
    }

    /// Restore from a snapshot
    pub async fn restore_snapshot(&self, snapshot_path: &str) -> Result<(), StorageError> {
        let mut tree = self.lsm_tree.write().await;
        tree.restore_snapshot(snapshot_path).await
    }

    /// Close the storage engine
    pub async fn close(&self) -> Result<(), StorageError> {
        info!("Closing storage engine");
        let mut tree = self.lsm_tree.write().await;
        tree.close().await
    }
}

/// Storage statistics
#[derive(Debug, Clone, serde::Serialize)]
pub struct StorageStats {
    pub total_size_bytes: u64,
    pub key_count: u64,
    pub sstable_count: u32,
    pub memtable_size: u32,
    pub level_stats: std::collections::HashMap<String, u64>,
    pub performance_metrics: std::collections::HashMap<String, f64>,
}

impl Default for StorageStats {
    fn default() -> Self {
        Self {
            total_size_bytes: 0,
            key_count: 0,
            sstable_count: 0,
            memtable_size: 0,
            level_stats: std::collections::HashMap::new(),
            performance_metrics: std::collections::HashMap::new(),
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use tempfile::tempdir;

    #[tokio::test]
    async fn test_storage_engine_basic_operations() {
        let temp_dir = tempdir().unwrap();
        let config = StorageConfig {
            data_dir: temp_dir.path().to_str().unwrap().to_string(),
            ..Default::default()
        };

        let engine = StorageEngine::new(config).await.unwrap();

        // Test write and read
        engine.write(b"key1", b"value1").await.unwrap();
        let value = engine.read(b"key1").await.unwrap();
        assert_eq!(value, Some(b"value1".to_vec()));

        // Test scan
        engine.write(b"key2", b"value2").await.unwrap();
        let results = engine.scan(b"key1", b"key3", Some(10)).await.unwrap();
        assert_eq!(results.len(), 2);

        // Test delete
        engine.delete(b"key1").await.unwrap();
        let value = engine.read(b"key1").await.unwrap();
        assert_eq!(value, None);

        engine.close().await.unwrap();
    }

    #[tokio::test]
    async fn test_vector_operations() {
        let temp_dir = tempdir().unwrap();
        let config = StorageConfig {
            data_dir: temp_dir.path().to_str().unwrap().to_string(),
            ..Default::default()
        };

        let engine = StorageEngine::new(config).await.unwrap();

        // Create vector index
        engine.create_vector_index("test_index", 3).await.unwrap();

        // Add vectors
        let vector1 = vec![1.0, 2.0, 3.0];
        let vector2 = vec![4.0, 5.0, 6.0];
        
        engine.add_vector("test_index", b"id1", &vector1).await.unwrap();
        engine.add_vector("test_index", b"id2", &vector2).await.unwrap();

        // Search vectors
        let query_vector = vec![1.0, 2.0, 3.0];
        let results = engine.search_vectors("test_index", &query_vector, 2).await.unwrap();
        
        assert!(!results.is_empty());

        engine.close().await.unwrap();
    }
} 