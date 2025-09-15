use std::collections::BTreeMap;
use std::path::Path;
use std::sync::Arc;
use tokio::sync::RwLock;
use tracing::{debug, info, warn};

use crate::memtable::MemTable;
use crate::sstable::SSTable;
use crate::vector_index::VectorIndexManager;
use crate::error::{StorageError, StorageResult};
use crate::StorageConfig;

/// LSM Tree implementation
pub struct LSMTree {
    config: StorageConfig,
    memtable: Arc<RwLock<MemTable>>,
    sstables: Arc<RwLock<Vec<SSTable>>>,
    vector_indices: Arc<RwLock<VectorIndexManager>>,
    write_ahead_log: Option<std::fs::File>,
}

impl LSMTree {
    /// Create a new LSM tree
    pub async fn new(config: StorageConfig) -> StorageResult<Self> {
        info!("Creating LSM tree with config: {:?}", config);

        // Ensure data directory exists
        std::fs::create_dir_all(&config.data_dir)?;

        let memtable = Arc::new(RwLock::new(MemTable::new(config.memtable_size_limit)));
        let sstables = Arc::new(RwLock::new(Vec::new()));
        let vector_indices = Arc::new(RwLock::new(VectorIndexManager::new(&config.data_dir)?));

        // Initialize write-ahead log
        let wal_path = Path::new(&config.data_dir).join("wal.log");
        let write_ahead_log = std::fs::OpenOptions::new()
            .create(true)
            .append(true)
            .open(wal_path)?;

        Ok(Self {
            config,
            memtable,
            sstables,
            vector_indices,
            write_ahead_log: Some(write_ahead_log),
        })
    }

    /// Write a key-value pair
    pub async fn write(&mut self, key: &[u8], value: &[u8]) -> StorageResult<()> {
        debug!("Writing key: {:?}", String::from_utf8_lossy(key));

        // Write to WAL first
        self.write_to_wal(key, value).await?;

        // Write to memtable
        let mut memtable = self.memtable.write().await;
        memtable.put(key.to_vec(), value.to_vec());

        // Check if memtable needs to be flushed
        if memtable.size() >= self.config.memtable_size_limit {
            self.flush_memtable().await?;
        }

        Ok(())
    }

    /// Read a value by key
    pub async fn read(&self, key: &[u8]) -> StorageResult<Option<Vec<u8>>> {
        debug!("Reading key: {:?}", String::from_utf8_lossy(key));

        // First check memtable
        let memtable = self.memtable.read().await;
        if let Some(value) = memtable.get(key) {
            return Ok(Some(value.clone()));
        }
        drop(memtable);

        // Then check SSTables (from newest to oldest)
        let sstables = self.sstables.read().await;
        for sstable in sstables.iter().rev() {
            if let Some(value) = sstable.get(key)? {
                return Ok(Some(value));
            }
        }

        Ok(None)
    }

    /// Scan key-value pairs in a range
    pub async fn scan(
        &self,
        start_key: &[u8],
        end_key: &[u8],
        limit: Option<usize>,
    ) -> StorageResult<Vec<(Vec<u8>, Vec<u8>)>> {
        debug!(
            "Scanning from {:?} to {:?}",
            String::from_utf8_lossy(start_key),
            String::from_utf8_lossy(end_key)
        );

        let mut results = Vec::new();
        let mut seen_keys = std::collections::HashSet::new();

        // Scan memtable
        let memtable = self.memtable.read().await;
        for (key, value) in memtable.scan(start_key, end_key) {
            if !seen_keys.contains(&key) {
                results.push((key.clone(), value.clone()));
                seen_keys.insert(key);
            }
        }
        drop(memtable);

        // Scan SSTables
        let sstables = self.sstables.read().await;
        for sstable in sstables.iter() {
            let sstable_results = sstable.scan(start_key, end_key)?;
            for (key, value) in sstable_results {
                if !seen_keys.contains(&key) {
                    results.push((key.clone(), value));
                    seen_keys.insert(key);
                }
            }
        }

        // Sort by key and apply limit
        results.sort_by(|a, b| a.0.cmp(&b.0));
        if let Some(limit) = limit {
            results.truncate(limit);
        }

        Ok(results)
    }

    /// Delete a key
    pub async fn delete(&mut self, key: &[u8]) -> StorageResult<()> {
        debug!("Deleting key: {:?}", String::from_utf8_lossy(key));

        // Write tombstone to WAL
        self.write_to_wal(key, b"__TOMBSTONE__").await?;

        // Add tombstone to memtable
        let mut memtable = self.memtable.write().await;
        memtable.put(key.to_vec(), b"__TOMBSTONE__".to_vec());

        Ok(())
    }

    /// Create a vector index
    pub async fn create_vector_index(&mut self, index_name: &str, dimensions: usize) -> StorageResult<()> {
        info!("Creating vector index: {} with {} dimensions", index_name, dimensions);
        
        let mut indices = self.vector_indices.write().await;
        indices.create_index(index_name, dimensions).await
    }

    /// Add a vector to an index
    pub async fn add_vector(&mut self, index_name: &str, id: &[u8], vector: &[f32]) -> StorageResult<()> {
        debug!("Adding vector to index: {}", index_name);
        
        let mut indices = self.vector_indices.write().await;
        indices.add_vector(index_name, id, vector).await
    }

    /// Search vectors
    pub async fn search_vectors(
        &self,
        index_name: &str,
        query_vector: &[f32],
        k: usize,
    ) -> StorageResult<Vec<(Vec<u8>, f32)>> {
        debug!("Searching vectors in index: {} with k={}", index_name, k);
        
        let indices = self.vector_indices.read().await;
        indices.search(index_name, query_vector, k).await
    }

    /// Compact the storage
    pub async fn compact(&mut self) -> StorageResult<()> {
        info!("Starting compaction");

        // Flush memtable if it has data
        let memtable_size = self.memtable.read().await.size();
        if memtable_size > 0 {
            self.flush_memtable().await?;
        }

        // Compact SSTables
        let mut sstables = self.sstables.write().await;
        if sstables.len() > 1 {
            self.merge_sstables(&mut sstables).await?;
        }

        info!("Compaction completed");
        Ok(())
    }

    /// Get storage statistics
    pub async fn get_stats(&self) -> StorageResult<crate::StorageStats> {
        let memtable_size = self.memtable.read().await.size();
        let sstables = self.sstables.read().await;
        let sstable_count = sstables.len() as u32;
        
        let mut total_size = 0u64;
        let mut key_count = 0u64;
        let mut level_stats = std::collections::HashMap::new();

        for (level, sstable) in sstables.iter().enumerate() {
            let stats = sstable.get_stats()?;
            total_size += stats.size_bytes;
            key_count += stats.key_count;
            level_stats.insert(format!("L{}", level), stats.size_bytes);
        }

        Ok(crate::StorageStats {
            total_size_bytes: total_size,
            key_count,
            sstable_count,
            memtable_size: memtable_size as u32,
            level_stats,
            performance_metrics: std::collections::HashMap::new(),
        })
    }

    /// Create a snapshot
    pub async fn create_snapshot(&self, snapshot_path: &str) -> StorageResult<()> {
        info!("Creating snapshot at: {}", snapshot_path);
        
        // Create snapshot directory
        std::fs::create_dir_all(snapshot_path)?;

        // Copy SSTables
        let sstables = self.sstables.read().await;
        for (i, sstable) in sstables.iter().enumerate() {
            let snapshot_file = format!("{}/sstable_{}.sst", snapshot_path, i);
            sstable.copy_to(&snapshot_file)?;
        }

        // Copy vector indices
        let indices = self.vector_indices.read().await;
        indices.create_snapshot(snapshot_path).await?;

        info!("Snapshot created successfully");
        Ok(())
    }

    /// Restore from a snapshot
    pub async fn restore_snapshot(&mut self, snapshot_path: &str) -> StorageResult<()> {
        info!("Restoring from snapshot: {}", snapshot_path);
        
        // Clear current data
        let mut sstables = self.sstables.write().await;
        sstables.clear();
        drop(sstables);

        // Restore SSTables
        let snapshot_dir = std::fs::read_dir(snapshot_path)?;
        for entry in snapshot_dir {
            let entry = entry?;
            let path = entry.path();
            if path.extension().and_then(|s| s.to_str()) == Some("sst") {
                let sstable = SSTable::from_file(&path)?;
                let mut sstables = self.sstables.write().await;
                sstables.push(sstable);
            }
        }

        // Restore vector indices
        let mut indices = self.vector_indices.write().await;
        indices.restore_snapshot(snapshot_path).await?;

        info!("Snapshot restored successfully");
        Ok(())
    }

    /// Close the LSM tree
    pub async fn close(&mut self) -> StorageResult<()> {
        info!("Closing LSM tree");

        // Flush memtable
        if self.memtable.read().await.size() > 0 {
            self.flush_memtable().await?;
        }

        // Close WAL
        if let Some(wal) = self.write_ahead_log.take() {
            wal.sync_all()?;
        }

        // Close vector indices
        let mut indices = self.vector_indices.write().await;
        indices.close().await?;

        info!("LSM tree closed successfully");
        Ok(())
    }

    /// Write to write-ahead log
    async fn write_to_wal(&mut self, key: &[u8], value: &[u8]) -> StorageResult<()> {
        if let Some(wal) = &mut self.write_ahead_log {
            let entry = WalEntry {
                key: key.to_vec(),
                value: value.to_vec(),
                timestamp: chrono::Utc::now().timestamp_millis(),
            };
            let data = bincode::serialize(&entry)?;
            wal.write_all(&data)?;
            wal.write_all(b"\n")?;
            wal.flush()?;
        }
        Ok(())
    }

    /// Flush memtable to SSTable
    async fn flush_memtable(&mut self) -> StorageResult<()> {
        info!("Flushing memtable to SSTable");

        // Get memtable data
        let mut memtable = self.memtable.write().await;
        let data = memtable.get_all();
        memtable.clear();

        if data.is_empty() {
            return Ok(());
        }

        // Create new SSTable
        let sstable_path = format!("{}/sstable_{}.sst", self.config.data_dir, chrono::Utc::now().timestamp_millis());
        let sstable = SSTable::create(&sstable_path, data, self.config.bloom_filter_bits)?;

        // Add to SSTables list
        let mut sstables = self.sstables.write().await;
        sstables.push(sstable);

        info!("Memtable flushed successfully");
        Ok(())
    }

    /// Merge SSTables
    async fn merge_sstables(&self, sstables: &mut Vec<SSTable>) -> StorageResult<()> {
        info!("Merging {} SSTables", sstables.len());

        if sstables.len() < 2 {
            return Ok(());
        }

        // Sort SSTables by key range
        sstables.sort_by(|a, b| a.get_min_key().cmp(&b.get_min_key()));

        // Merge overlapping SSTables
        let mut merged_data = BTreeMap::new();
        for sstable in sstables.iter() {
            let data = sstable.get_all()?;
            for (key, value) in data {
                merged_data.insert(key, value);
            }
        }

        // Create new merged SSTable
        let merged_path = format!("{}/merged_{}.sst", self.config.data_dir, chrono::Utc::now().timestamp_millis());
        let merged_sstable = SSTable::create(&merged_path, merged_data.into_iter().collect(), self.config.bloom_filter_bits)?;

        // Replace old SSTables with merged one
        sstables.clear();
        sstables.push(merged_sstable);

        info!("SSTables merged successfully");
        Ok(())
    }
}

/// Write-ahead log entry
#[derive(Debug, serde::Serialize, serde::Deserialize)]
struct WalEntry {
    key: Vec<u8>,
    value: Vec<u8>,
    timestamp: i64,
} 