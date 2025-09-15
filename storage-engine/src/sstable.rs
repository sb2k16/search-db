use std::collections::BTreeMap;
use std::fs::{File, OpenOptions};
use std::io::{Read, Write, Seek, SeekFrom};
use std::path::Path;
use tracing::{debug, info};

use crate::error::{StorageError, StorageResult};

/// SSTable statistics
#[derive(Debug, Clone)]
pub struct SSTableStats {
    pub size_bytes: u64,
    pub key_count: u64,
    pub min_key: Vec<u8>,
    pub max_key: Vec<u8>,
}

/// SSTable for on-disk storage
pub struct SSTable {
    file_path: String,
    stats: SSTableStats,
    bloom_filter: bloom::BloomFilter,
    index: BTreeMap<Vec<u8>, u64>, // key -> offset
}

impl SSTable {
    /// Create a new SSTable from data
    pub fn create(file_path: &str, data: Vec<(Vec<u8>, Vec<u8>)>, bloom_bits: usize) -> StorageResult<Self> {
        info!("Creating SSTable at: {}", file_path);

        if data.is_empty() {
            return Err(StorageError::Configuration("Cannot create empty SSTable".to_string()));
        }

        let mut file = File::create(file_path)?;
        let mut index = BTreeMap::new();
        let mut bloom_filter = bloom::BloomFilter::with_rate(0.01, data.len(), bloom_bits);
        
        let mut min_key = data[0].0.clone();
        let mut max_key = data[0].0.clone();
        let mut key_count = 0u64;
        let mut current_offset = 0u64;

        // Write header
        let header = SSTableHeader {
            magic: *b"NEURFIND_SST",
            version: 1,
            key_count: data.len() as u64,
            bloom_bits,
        };
        let header_bytes = bincode::serialize(&header)?;
        file.write_all(&(header_bytes.len() as u32).to_le_bytes())?;
        file.write_all(&header_bytes)?;
        current_offset += 4 + header_bytes.len() as u64;

        // Write data
        for (key, value) in data {
            // Update min/max keys
            if key < min_key {
                min_key = key.clone();
            }
            if key > max_key {
                max_key = key.clone();
            }

            // Add to bloom filter
            bloom_filter.insert(&key);

            // Record index entry
            index.insert(key.clone(), current_offset);

            // Write key-value pair
            let kv_entry = KVEntry {
                key_len: key.len() as u32,
                value_len: value.len() as u32,
                key,
                value,
            };
            let entry_bytes = bincode::serialize(&kv_entry)?;
            file.write_all(&(entry_bytes.len() as u32).to_le_bytes())?;
            file.write_all(&entry_bytes)?;
            
            current_offset += 4 + entry_bytes.len() as u64;
            key_count += 1;
        }

        // Write index
        let index_offset = current_offset;
        let index_bytes = bincode::serialize(&index)?;
        file.write_all(&(index_bytes.len() as u64).to_le_bytes())?;
        file.write_all(&index_bytes)?;

        // Write bloom filter
        let bloom_bytes = bincode::serialize(&bloom_filter)?;
        file.write_all(&(bloom_bytes.len() as u32).to_le_bytes())?;
        file.write_all(&bloom_bytes)?;

        // Write footer
        let footer = SSTableFooter {
            index_offset,
            bloom_offset: index_offset + 8 + index_bytes.len() as u64,
        };
        let footer_bytes = bincode::serialize(&footer)?;
        file.write_all(&footer_bytes)?;

        file.flush()?;

        let stats = SSTableStats {
            size_bytes: file.metadata()?.len(),
            key_count,
            min_key,
            max_key,
        };

        info!("SSTable created successfully: {} keys, {} bytes", key_count, stats.size_bytes);

        Ok(Self {
            file_path: file_path.to_string(),
            stats,
            bloom_filter,
            index,
        })
    }

    /// Load SSTable from file
    pub fn from_file(file_path: &Path) -> StorageResult<Self> {
        info!("Loading SSTable from: {:?}", file_path);

        let mut file = File::open(file_path)?;
        
        // Read header
        let mut header_len_bytes = [0u8; 4];
        file.read_exact(&mut header_len_bytes)?;
        let header_len = u32::from_le_bytes(header_len_bytes) as usize;

        let mut header_bytes = vec![0u8; header_len];
        file.read_exact(&mut header_bytes)?;
        let header: SSTableHeader = bincode::deserialize(&header_bytes)?;

        // Validate magic
        if header.magic != *b"NEURFIND_SST" {
            return Err(StorageError::CorruptedData("Invalid SSTable magic".to_string()));
        }

        // Read footer to get offsets
        file.seek(SeekFrom::End(-(bincode::serialized_size(&SSTableFooter::default())? as i64)))?;
        let mut footer_bytes = vec![0u8; bincode::serialized_size(&SSTableFooter::default())? as usize];
        file.read_exact(&mut footer_bytes)?;
        let footer: SSTableFooter = bincode::deserialize(&footer_bytes)?;

        // Read bloom filter
        file.seek(SeekFrom::Start(footer.bloom_offset))?;
        let mut bloom_len_bytes = [0u8; 4];
        file.read_exact(&mut bloom_len_bytes)?;
        let bloom_len = u32::from_le_bytes(bloom_len_bytes) as usize;

        let mut bloom_bytes = vec![0u8; bloom_len];
        file.read_exact(&mut bloom_bytes)?;
        let bloom_filter: bloom::BloomFilter = bincode::deserialize(&bloom_bytes)?;

        // Read index
        file.seek(SeekFrom::Start(footer.index_offset))?;
        let mut index_len_bytes = [0u8; 8];
        file.read_exact(&mut index_len_bytes)?;
        let index_len = u64::from_le_bytes(index_len_bytes) as usize;

        let mut index_bytes = vec![0u8; index_len];
        file.read_exact(&mut index_bytes)?;
        let index: BTreeMap<Vec<u8>, u64> = bincode::deserialize(&index_bytes)?;

        // Calculate stats
        let metadata = file.metadata()?;
        let mut min_key = Vec::new();
        let mut max_key = Vec::new();
        
        for key in index.keys() {
            if min_key.is_empty() || key < &min_key {
                min_key = key.clone();
            }
            if max_key.is_empty() || key > &max_key {
                max_key = key.clone();
            }
        }

        let stats = SSTableStats {
            size_bytes: metadata.len(),
            key_count: header.key_count,
            min_key,
            max_key,
        };

        info!("SSTable loaded successfully: {} keys, {} bytes", stats.key_count, stats.size_bytes);

        Ok(Self {
            file_path: file_path.to_string_lossy().to_string(),
            stats,
            bloom_filter,
            index,
        })
    }

    /// Get a value by key
    pub fn get(&self, key: &[u8]) -> StorageResult<Option<Vec<u8>>> {
        // Check bloom filter first
        if !self.bloom_filter.contains(key) {
            return Ok(None);
        }

        // Check if key exists in index
        let offset = match self.index.get(key) {
            Some(offset) => *offset,
            None => return Ok(None),
        };

        // Read from file
        let mut file = File::open(&self.file_path)?;
        file.seek(SeekFrom::Start(offset))?;

        let mut entry_len_bytes = [0u8; 4];
        file.read_exact(&mut entry_len_bytes)?;
        let entry_len = u32::from_le_bytes(entry_len_bytes) as usize;

        let mut entry_bytes = vec![0u8; entry_len];
        file.read_exact(&mut entry_bytes)?;
        let entry: KVEntry = bincode::deserialize(&entry_bytes)?;

        // Check for tombstone
        if entry.value == b"__TOMBSTONE__" {
            return Ok(None);
        }

        Ok(Some(entry.value))
    }

    /// Scan key-value pairs in a range
    pub fn scan(&self, start_key: &[u8], end_key: &[u8]) -> StorageResult<Vec<(Vec<u8>, Vec<u8>)>> {
        let mut results = Vec::new();
        let mut file = File::open(&self.file_path)?;

        for (key, offset) in self.index.range(start_key..=end_key) {
            file.seek(SeekFrom::Start(*offset))?;

            let mut entry_len_bytes = [0u8; 4];
            file.read_exact(&mut entry_len_bytes)?;
            let entry_len = u32::from_le_bytes(entry_len_bytes) as usize;

            let mut entry_bytes = vec![0u8; entry_len];
            file.read_exact(&mut entry_bytes)?;
            let entry: KVEntry = bincode::deserialize(&entry_bytes)?;

            // Skip tombstones
            if entry.value != b"__TOMBSTONE__" {
                results.push((entry.key, entry.value));
            }
        }

        Ok(results)
    }

    /// Get all key-value pairs
    pub fn get_all(&self) -> StorageResult<Vec<(Vec<u8>, Vec<u8>)>> {
        self.scan(&[], &[u8::MAX; 1])
    }

    /// Get statistics
    pub fn get_stats(&self) -> StorageResult<SSTableStats> {
        Ok(self.stats.clone())
    }

    /// Get minimum key
    pub fn get_min_key(&self) -> &[u8] {
        &self.stats.min_key
    }

    /// Get maximum key
    pub fn get_max_key(&self) -> &[u8] {
        &self.stats.max_key
    }

    /// Copy SSTable to another location
    pub fn copy_to(&self, dest_path: &str) -> StorageResult<()> {
        std::fs::copy(&self.file_path, dest_path)?;
        Ok(())
    }

    /// Get file path
    pub fn file_path(&self) -> &str {
        &self.file_path
    }
}

/// SSTable header
#[derive(Debug, serde::Serialize, serde::Deserialize)]
struct SSTableHeader {
    magic: [u8; 12],
    version: u32,
    key_count: u64,
    bloom_bits: usize,
}

/// SSTable footer
#[derive(Debug, serde::Serialize, serde::Deserialize)]
struct SSTableFooter {
    index_offset: u64,
    bloom_offset: u64,
}

impl Default for SSTableFooter {
    fn default() -> Self {
        Self {
            index_offset: 0,
            bloom_offset: 0,
        }
    }
}

/// Key-value entry
#[derive(Debug, serde::Serialize, serde::Deserialize)]
struct KVEntry {
    key_len: u32,
    value_len: u32,
    key: Vec<u8>,
    value: Vec<u8>,
}

#[cfg(test)]
mod tests {
    use super::*;
    use tempfile::tempdir;

    #[test]
    fn test_sstable_creation_and_loading() {
        let temp_dir = tempdir().unwrap();
        let file_path = temp_dir.path().join("test.sst");

        let data = vec![
            (b"key1".to_vec(), b"value1".to_vec()),
            (b"key2".to_vec(), b"value2".to_vec()),
            (b"key3".to_vec(), b"value3".to_vec()),
        ];

        // Create SSTable
        let sstable = SSTable::create(file_path.to_str().unwrap(), data, 10).unwrap();

        // Load SSTable
        let loaded_sstable = SSTable::from_file(&file_path).unwrap();

        // Verify data
        assert_eq!(sstable.get_stats().unwrap().key_count, 3);
        assert_eq!(loaded_sstable.get_stats().unwrap().key_count, 3);

        // Test get operations
        assert_eq!(sstable.get(b"key1").unwrap(), Some(b"value1".to_vec()));
        assert_eq!(sstable.get(b"key2").unwrap(), Some(b"value2".to_vec()));
        assert_eq!(sstable.get(b"nonexistent").unwrap(), None);
    }

    #[test]
    fn test_sstable_scan() {
        let temp_dir = tempdir().unwrap();
        let file_path = temp_dir.path().join("test.sst");

        let data = vec![
            (b"key1".to_vec(), b"value1".to_vec()),
            (b"key2".to_vec(), b"value2".to_vec()),
            (b"key3".to_vec(), b"value3".to_vec()),
        ];

        let sstable = SSTable::create(file_path.to_str().unwrap(), data, 10).unwrap();

        let results = sstable.scan(b"key1", b"key2").unwrap();
        assert_eq!(results.len(), 2);
        assert_eq!(results[0].0, b"key1");
        assert_eq!(results[1].0, b"key2");
    }

    #[test]
    fn test_sstable_tombstones() {
        let temp_dir = tempdir().unwrap();
        let file_path = temp_dir.path().join("test.sst");

        let data = vec![
            (b"key1".to_vec(), b"value1".to_vec()),
            (b"key2".to_vec(), b"__TOMBSTONE__".to_vec()),
            (b"key3".to_vec(), b"value3".to_vec()),
        ];

        let sstable = SSTable::create(file_path.to_str().unwrap(), data, 10).unwrap();

        // Tombstone should return None
        assert_eq!(sstable.get(b"key2").unwrap(), None);
        
        // Other keys should work normally
        assert_eq!(sstable.get(b"key1").unwrap(), Some(b"value1".to_vec()));
        assert_eq!(sstable.get(b"key3").unwrap(), Some(b"value3".to_vec()));
    }
} 