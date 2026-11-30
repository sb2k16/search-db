# NeuraFind Storage Engine: Deep Dive

## Table of Contents

1. [Overview](#overview)
2. [LSM-Tree Architecture](#lsm-tree-architecture)
3. [Memtable Implementation](#memtable-implementation)
4. [SSTable Implementation](#sstable-implementation)
5. [Compaction Strategy](#compaction-strategy)
6. [Vector Search Implementation](#vector-search-implementation)
7. [Unified Storage Architecture](#unified-storage-architecture)
8. [Write-Ahead Log (WAL)](#write-ahead-log-wal)
9. [Performance Optimizations](#performance-optimizations)
10. [Error Handling](#error-handling)
11. [Testing and Validation](#testing-and-validation)

---

## Overview

The NeuraFind Storage Engine is a high-performance, LSM-tree based storage system implemented in Rust. It provides efficient key-value storage with vector search capabilities, designed for high write throughput and low read latency.

### Key Features

- **LSM-Tree Storage**: Efficient write-optimized storage
- **Vector Search**: HNSW-based approximate nearest neighbor search
- **Compaction**: Background compaction for space efficiency
- **Durability**: Write-ahead logging for crash recovery
- **Concurrency**: Lock-free operations where possible
- **FFI Interface**: C-compatible interface for Go integration

### Architecture Overview

```mermaid
graph TB
    Client[Go Client] --> FFI[FFI Interface]
    FFI --> StorageEngine[Storage Engine]
    
    StorageEngine --> Memtable[Memtable]
    StorageEngine --> WAL[Write-Ahead Log]
    StorageEngine --> SSTables[SSTables]
    StorageEngine --> VectorIndex[Vector Index]
    
    Memtable --> Flush[Flush Process]
    Flush --> SSTables
    
    SSTables --> Compaction[Compaction Process]
    Compaction --> SSTables
    
    VectorIndex --> HNSW[HNSW Graph]
    VectorIndex --> VectorStore[Vector Storage]
```

---

## LSM-Tree Architecture

The LSM-tree (Log-Structured Merge-tree) is the core data structure that provides efficient write operations and space-efficient storage.

### LSM-Tree Levels

```
Level 0: [Memtable] -> [SSTable1, SSTable2, SSTable3, ...] (Newest)
Level 1: [SSTable1, SSTable2, SSTable3, ...] (10x size of L0)
Level 2: [SSTable1, SSTable2, SSTable3, ...] (10x size of L1)
...
Level N: [SSTable1, SSTable2, SSTable3, ...] (10x size of L(N-1))
```

### Key Operations

**Write Operation:**
1. Write to memtable (in-memory)
2. Write to WAL (durability)
3. Flush memtable to L0 when full

**Read Operation:**
1. Check memtable first
2. Check L0 SSTables (newest first)
3. Check L1, L2, ... SSTables
4. Return first found value

**Compaction:**
1. Merge SSTables from level N to level N+1
2. Remove duplicate keys
3. Maintain sorted order

### Implementation

```rust
pub struct LSMTree {
    config: StorageConfig,
    memtable: Arc<RwLock<Memtable>>,
    sstables: Arc<RwLock<Vec<Vec<SSTable>>>>, // [level][sstable]
    vector_indexes: Arc<RwLock<HashMap<String, VectorIndex>>>,
    wal: Arc<RwLock<WAL>>,
    compaction_scheduler: Arc<CompactionScheduler>,
}

impl LSMTree {
    pub async fn new(config: StorageConfig) -> Result<Self, StorageError> {
        let memtable = Arc::new(RwLock::new(Memtable::new()));
        let sstables = Arc::new(RwLock::new(vec![vec![]; config.max_levels]));
        let vector_indexes = Arc::new(RwLock::new(HashMap::new()));
        let wal = Arc::new(RwLock::new(WAL::new(&config.data_dir)?));
        let compaction_scheduler = Arc::new(CompactionScheduler::new(config.clone()));

        Ok(Self {
            config,
            memtable,
            sstables,
            vector_indexes,
            wal,
            compaction_scheduler,
        })
    }

    pub async fn write(&mut self, key: &[u8], value: &[u8]) -> Result<(), StorageError> {
        // Write to WAL first for durability
        self.wal.write().await.append(key, value).await?;

        // Write to memtable
        {
            let mut memtable = self.memtable.write().await;
            memtable.insert(key.to_vec(), value.to_vec());

            // Check if memtable needs to be flushed
            if memtable.size() >= self.config.memtable_size_limit {
                self.flush_memtable().await?;
            }
        }

        Ok(())
    }

    pub async fn read(&self, key: &[u8]) -> Result<Option<Vec<u8>>, StorageError> {
        // First check memtable
        {
            let memtable = self.memtable.read().await;
            if let Some(value) = memtable.get(key) {
                return Ok(Some(value.clone()));
            }
        }

        // Then check SSTables level by level
        let sstables = self.sstables.read().await;
        for level in sstables.iter() {
            for sstable in level.iter().rev() { // Check newest first
                if let Some(value) = sstable.get(key)? {
                    return Ok(Some(value));
                }
            }
        }

        Ok(None)
    }
}
```

---

## Memtable Implementation

The memtable is an in-memory data structure that holds recent writes before they are flushed to disk.

### Data Structure

```rust
pub struct Memtable {
    data: BTreeMap<Vec<u8>, Vec<u8>>,
    size: usize,
    max_size: usize,
}

impl Memtable {
    pub fn new() -> Self {
        Self {
            data: BTreeMap::new(),
            size: 0,
            max_size: 64 * 1024 * 1024, // 64MB default
        }
    }

    pub fn insert(&mut self, key: Vec<u8>, value: Vec<u8>) {
        let key_size = key.len();
        let value_size = value.len();
        
        // Update size accounting
        if let Some(old_value) = self.data.insert(key, value) {
            self.size -= old_value.len();
        }
        
        self.size += key_size + value_size;
    }

    pub fn get(&self, key: &[u8]) -> Option<&Vec<u8>> {
        self.data.get(key)
    }

    pub fn size(&self) -> usize {
        self.size
    }

    pub fn is_full(&self) -> bool {
        self.size >= self.max_size
    }

    pub fn iter(&self) -> impl Iterator<Item = (&Vec<u8>, &Vec<u8>)> {
        self.data.iter()
    }
}
```

### Flush Process

When the memtable reaches its size limit, it's flushed to disk as an SSTable.

```rust
impl LSMTree {
    async fn flush_memtable(&mut self) -> Result<(), StorageError> {
        // Create new memtable
        let old_memtable = std::mem::replace(
            &mut *self.memtable.write().await,
            Memtable::new()
        );

        // Create SSTable from memtable
        let sstable = SSTable::from_memtable(old_memtable, &self.config).await?;

        // Add to L0
        {
            let mut sstables = self.sstables.write().await;
            sstables[0].push(sstable);
        }

        // Trigger compaction if needed
        self.compaction_scheduler.schedule_compaction(0).await;

        Ok(())
    }
}
```

---

## SSTable Implementation

SSTables (Sorted String Tables) are immutable on-disk data structures that store key-value pairs in sorted order.

### File Format

```
+------------------+
| Header           | (Magic number, version, key count, etc.)
+------------------+
| Index Block      | (Key -> offset mapping)
+------------------+
| Bloom Filter     | (Optional, for fast key existence check)
+------------------+
| Data Block 1     | (Key-value pairs)
+------------------+
| Data Block 2     | (Key-value pairs)
+------------------+
| ...              |
+------------------+
| Footer           | (Checksums, metadata)
+------------------+
```

### Implementation

```rust
pub struct SSTable {
    file_path: PathBuf,
    index: BTreeMap<Vec<u8>, u64>, // Key -> offset
    bloom_filter: Option<BloomFilter>,
    key_count: u64,
    data_size: u64,
}

impl SSTable {
    pub async fn from_memtable(
        memtable: Memtable,
        config: &StorageConfig,
    ) -> Result<Self, StorageError> {
        let file_path = generate_sstable_path(config);
        let mut file = File::create(&file_path).await?;
        
        let mut index = BTreeMap::new();
        let mut bloom_filter = BloomFilter::new(config.bloom_filter_bits);
        let mut key_count = 0;
        let mut data_size = 0;

        // Write header
        let header = SSTableHeader {
            magic: SSTABLE_MAGIC,
            version: SSTABLE_VERSION,
            key_count: 0, // Will be updated later
            data_size: 0, // Will be updated later
        };
        file.write_all(&header.serialize()).await?;

        // Write data blocks
        for (key, value) in memtable.iter() {
            let offset = file.stream_position().await?;
            
            // Write key-value pair
            let kv = KeyValuePair {
                key: key.clone(),
                value: value.clone(),
            };
            file.write_all(&kv.serialize()).await?;
            
            // Update index
            index.insert(key.clone(), offset);
            bloom_filter.insert(key);
            key_count += 1;
            data_size += key.len() + value.len();
        }

        // Update header with actual counts
        file.seek(SeekFrom::Start(0)).await?;
        let header = SSTableHeader {
            magic: SSTABLE_MAGIC,
            version: SSTABLE_VERSION,
            key_count,
            data_size,
        };
        file.write_all(&header.serialize()).await?;

        Ok(SSTable {
            file_path,
            index,
            bloom_filter: Some(bloom_filter),
            key_count,
            data_size,
        })
    }

    pub async fn get(&self, key: &[u8]) -> Result<Option<Vec<u8>>, StorageError> {
        // Check bloom filter first
        if let Some(ref bloom) = self.bloom_filter {
            if !bloom.contains(key) {
                return Ok(None);
            }
        }

        // Check index
        let offset = match self.index.get(key) {
            Some(offset) => *offset,
            None => return Ok(None),
        };

        // Read value from file
        let mut file = File::open(&self.file_path).await?;
        file.seek(SeekFrom::Start(offset)).await?;
        
        let kv = KeyValuePair::deserialize(&mut file).await?;
        Ok(Some(kv.value))
    }
}
```

---

## Compaction Strategy

Compaction is the process of merging SSTables to reduce read amplification and reclaim space.

### Compaction Policies

**Size-Based Compaction:**
- Trigger when level size exceeds threshold
- Merge all SSTables in level N to level N+1
- Maintain size ratio between levels

**Leveled Compaction:**
- Each level is 10x larger than previous
- Merge overlapping SSTables
- Maintain sorted order

### Implementation

```rust
pub struct CompactionScheduler {
    config: StorageConfig,
    compaction_queue: Arc<Mutex<VecDeque<CompactionTask>>>,
}

impl CompactionScheduler {
    pub async fn schedule_compaction(&self, level: usize) {
        let task = CompactionTask {
            level,
            sstables: self.select_sstables_for_compaction(level).await,
        };
        
        self.compaction_queue.lock().await.push_back(task);
    }

    async fn select_sstables_for_compaction(&self, level: usize) -> Vec<SSTable> {
        // Implementation depends on compaction policy
        // For size-based: select all SSTables in level
        // For leveled: select overlapping SSTables
        todo!()
    }
}

pub struct CompactionTask {
    level: usize,
    sstables: Vec<SSTable>,
}

impl LSMTree {
    async fn compact_level(&mut self, task: CompactionTask) -> Result<(), StorageError> {
        let mut merged_data = BTreeMap::new();
        
        // Merge all SSTables in the task
        for sstable in task.sstables {
            for (key, value) in sstable.iter().await? {
                merged_data.insert(key, value);
            }
        }

        // Create new SSTable
        let new_sstable = SSTable::from_data(merged_data, &self.config).await?;

        // Update SSTable list
        {
            let mut sstables = self.sstables.write().await;
            
            // Remove old SSTables
            sstables[task.level].retain(|s| !task.sstables.contains(s));
            
            // Add new SSTable to next level
            if task.level + 1 < sstables.len() {
                sstables[task.level + 1].push(new_sstable);
            }
        }

        Ok(())
    }
}
```

---

## Vector Search Implementation

Vector search is implemented using the HNSW (Hierarchical Navigable Small World) algorithm for efficient approximate nearest neighbor search.

### HNSW Algorithm

HNSW builds a hierarchical graph structure where:
- Each node represents a vector
- Edges connect similar vectors
- Search starts from the top layer and navigates down
- Provides logarithmic search complexity

### Implementation

```rust
pub struct VectorIndex {
    name: String,
    dimensions: usize,
    similarity: VectorSimilarity,
    hnsw: HNSW,
    id_to_vector: HashMap<Vec<u8>, Vec<f32>>,
}

impl VectorIndex {
    pub fn new(
        name: String,
        dimensions: usize,
        similarity: VectorSimilarity,
        config: &VectorIndexConfig,
    ) -> Self {
        let hnsw = HNSW::new(
            dimensions,
            config.max_connections,
            config.ef_construction,
            config.ef_search,
        );

        Self {
            name,
            dimensions,
            similarity,
            hnsw,
            id_to_vector: HashMap::new(),
        }
    }

    pub async fn add_vector(
        &mut self,
        id: &[u8],
        vector: &[f32],
    ) -> Result<(), StorageError> {
        if vector.len() != self.dimensions {
            return Err(StorageError::InvalidDimensions);
        }

        // Normalize vector if using cosine similarity
        let normalized_vector = if self.similarity == VectorSimilarity::Cosine {
            self.normalize_vector(vector)
        } else {
            vector.to_vec()
        };

        // Add to HNSW graph
        self.hnsw.insert(id.to_vec(), normalized_vector.clone());
        self.id_to_vector.insert(id.to_vec(), normalized_vector);

        Ok(())
    }

    pub async fn search(
        &self,
        query_vector: &[f32],
        k: usize,
    ) -> Result<Vec<(Vec<u8>, f32)>, StorageError> {
        if query_vector.len() != self.dimensions {
            return Err(StorageError::InvalidDimensions);
        }

        // Normalize query vector if using cosine similarity
        let normalized_query = if self.similarity == VectorSimilarity::Cosine {
            self.normalize_vector(query_vector)
        } else {
            query_vector.to_vec()
        };

        // Search in HNSW graph
        let results = self.hnsw.search(&normalized_query, k);
        
        // Calculate similarity scores
        let mut scored_results = Vec::new();
        for (id, distance) in results {
            let similarity = self.calculate_similarity(&normalized_query, &id);
            scored_results.push((id, similarity));
        }

        // Sort by similarity score (descending)
        scored_results.sort_by(|a, b| b.1.partial_cmp(&a.1).unwrap());
        
        Ok(scored_results)
    }

    fn calculate_similarity(&self, query: &[f32], id: &[u8]) -> f32 {
        let vector = &self.id_to_vector[id];
        
        match self.similarity {
            VectorSimilarity::Cosine => self.cosine_similarity(query, vector),
            VectorSimilarity::DotProduct => self.dot_product(query, vector),
            VectorSimilarity::Euclidean => self.euclidean_similarity(query, vector),
        }
    }

    fn cosine_similarity(&self, a: &[f32], b: &[f32]) -> f32 {
        let dot_product: f32 = a.iter().zip(b.iter()).map(|(x, y)| x * y).sum();
        let norm_a: f32 = a.iter().map(|x| x * x).sum::<f32>().sqrt();
        let norm_b: f32 = b.iter().map(|x| x * x).sum::<f32>().sqrt();
        
        dot_product / (norm_a * norm_b)
    }
}
```

---

## Unified Storage Architecture

### Overview

NeuraFind uses a **unified LSM-tree architecture** where both regular key-value data and vector data share the same underlying storage infrastructure. This design provides consistent durability, performance, and management while optimizing each data type for its specific use case.

### Architecture Components

```mermaid
graph TB
    subgraph "Single LSM-Tree"
        WAL[Write-Ahead Log]
        Memtable[Memtable]
        SSTables[SSTables]
    end
    
    subgraph "Vector Storage Layer"
        VectorIndex[VectorIndexManager]
        HNSW[HNSW Graph]
        VectorMap[HashMap<ID, Vector>]
    end
    
    subgraph "Data Types"
        RegularData[Regular Key-Value Data]
        VectorData[Vector Data]
    end
    
    RegularData --> WAL
    RegularData --> Memtable
    RegularData --> SSTables
    
    VectorData --> WAL
    VectorData --> VectorIndex
    VectorIndex --> VectorMap
    VectorIndex --> HNSW
```

### Storage Strategy

#### Regular Key-Value Data
- **Path**: Direct LSM-tree storage
- **Flow**: WAL → Memtable → SSTable
- **Operations**: Standard `write()`, `read()`, `delete()`
- **Persistence**: Full LSM-tree durability

#### Vector Data
- **Path**: Hybrid storage approach
- **In-Memory**: HNSW graph + HashMap for fast search
- **Persistence**: Vector metadata in LSM-tree, vector data serialized separately
- **Operations**: Specialized vector operations with LSM-tree integration

### Implementation Details

#### LSM-Tree Structure
```rust
pub struct LSMTree {
    config: StorageConfig,
    memtable: Arc<RwLock<MemTable>>,           // Single memtable for all data
    sstables: Arc<RwLock<Vec<SSTable>>>,       // Single set of SSTables
    vector_indices: Arc<RwLock<VectorIndexManager>>,  // Vector-specific index
    write_ahead_log: Option<std::fs::File>,    // Single WAL
}
```

#### Data Flow for Regular Data
```rust
pub async fn write(&mut self, key: &[u8], value: &[u8]) -> StorageResult<()> {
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
```

#### Data Flow for Vector Data
```rust
pub async fn add_vector(&mut self, index_name: &str, id: &[u8], vector: &[f32]) -> StorageResult<()> {
    // Vectors go to VectorIndexManager, not directly to LSM-tree
    let mut indices = self.vector_indices.write().await;
    indices.add_vector(index_name, id, vector).await
}
```

### Vector Storage Details

#### In-Memory Storage
```rust
pub struct VectorIndexManager {
    data_dir: String,
    indices: HashMap<String, HNSWIndex>,
}

struct HNSWIndex {
    dimensions: usize,
    max_connections: usize,
    ef_construction: usize,
    ef_search: usize,
    vectors: HashMap<Vec<u8>, Vec<f32>>,  // Vector ID -> Vector data
    hnsw: Option<hnsw::Hnsw<f32, euclidean::Euclidean>>,  // HNSW graph
}
```

#### Vector Addition Process
```rust
async fn add_vector(&mut self, id: &[u8], vector: &[f32]) -> StorageResult<()> {
    // 1. Validate dimensions
    if vector.len() != self.dimensions {
        return Err(StorageError::InvalidVectorDimensions { ... });
    }

    // 2. Store in memory HashMap
    self.vectors.insert(id.to_vec(), vector.to_vec());

    // 3. Add to HNSW graph for fast search
    if let Some(hnsw) = &mut self.hnsw {
        hnsw.insert(vector, id.to_vec());
    } else {
        // Create HNSW index if it doesn't exist
        let mut hnsw = hnsw::Hnsw::new(euclidean::Euclidean, ...);
        hnsw.insert(vector, id.to_vec());
        self.hnsw = Some(hnsw);
    }
    
    Ok(())
}
```

### Persistence Strategy

#### Snapshot Creation
```rust
pub async fn create_snapshot(&self, snapshot_path: &str) -> StorageResult<()> {
    // Copy SSTables (regular data)
    let sstables = self.sstables.read().await;
    for (i, sstable) in sstables.iter().enumerate() {
        let snapshot_file = format!("{}/sstable_{}.sst", snapshot_path, i);
        sstable.copy_to(&snapshot_file)?;
    }

    // Copy vector indices (vector data)
    let indices = self.vector_indices.read().await;
    indices.create_snapshot(snapshot_path).await?;
}
```

#### Vector Index Serialization
```rust
#[derive(Debug, serde::Serialize, serde::Deserialize)]
struct IndexData {
    dimensions: usize,
    max_connections: usize,
    ef_construction: usize,
    ef_search: usize,
    vectors: HashMap<Vec<u8>, Vec<f32>>,  // All vectors serialized
}

async fn save_to_file(&self, file_path: &str) -> StorageResult<()> {
    let data = IndexData {
        dimensions: self.dimensions,
        max_connections: self.max_connections,
        ef_construction: self.ef_construction,
        ef_search: self.ef_search,
        vectors: self.vectors.clone(),
    };

    let bytes = bincode::serialize(&data)?;
    std::fs::write(file_path, bytes)?;
    Ok(())
}
```

### Advantages of Unified Architecture

#### Consistency Benefits
- **Single WAL**: All operations (regular + vector) logged consistently
- **Unified Recovery**: Same crash recovery process for all data
- **Atomic Operations**: Vector and regular data operations can be coordinated
- **Simplified Backup**: Single snapshot contains all data

#### Performance Benefits
- **Optimized Paths**: Each data type uses its optimal storage path
- **Shared Infrastructure**: Common compaction, WAL, and management
- **Memory Efficiency**: Vectors in-memory, regular data on-disk as needed
- **Concurrent Access**: Different data types don't block each other

#### Operational Benefits
- **Single Management**: One set of SSTables, one compaction process
- **Unified Monitoring**: Same metrics and health checks for all data
- **Consistent Configuration**: Single configuration for all storage aspects
- **Simplified Deployment**: One storage engine handles all data types

### Data Separation Strategy

```mermaid
graph LR
    subgraph "Regular Data Flow"
        RD[Regular Data] --> WAL1[WAL]
        WAL1 --> MT1[Memtable]
        MT1 --> SST1[SSTable]
    end
    
    subgraph "Vector Data Flow"
        VD[Vector Data] --> WAL2[WAL]
        WAL2 --> VIM[VectorIndexManager]
        VIM --> VM[Vector Map]
        VIM --> HNSW[HNSW Graph]
        VIM --> PERSIST[Persistent Storage]
    end
    
    subgraph "Shared Infrastructure"
        WAL1 -.-> WAL2
        MT1 -.-> VIM
    end
```

### Recovery Process

#### Crash Recovery
1. **WAL Replay**: All operations (regular + vector) replayed from WAL
2. **Memtable Recovery**: Regular data restored to memtable
3. **Vector Index Recovery**: Vector indices rebuilt from persistent storage
4. **HNSW Reconstruction**: HNSW graphs rebuilt from vector data

#### Snapshot Recovery
1. **SSTable Restoration**: Regular data restored from SSTable snapshots
2. **Vector Index Loading**: Vector indices loaded from serialized files
3. **HNSW Rebuilding**: HNSW graphs reconstructed for fast search

### Configuration

#### Storage Configuration
```rust
pub struct StorageConfig {
    pub data_dir: String,
    pub memtable_size_limit: usize,
    pub sstable_size_limit: usize,
    pub max_levels: usize,
    pub bloom_filter_bits: usize,
    pub vector_index_config: VectorIndexConfig,  // Vector-specific config
}

pub struct VectorIndexConfig {
    pub dimensions: usize,
    pub max_connections: usize,
    pub ef_construction: usize,
    pub ef_search: usize,
}
```

### Monitoring and Metrics

#### Unified Metrics
- **Storage Size**: Total size across all data types
- **Operation Counts**: Separate counts for regular vs vector operations
- **Performance Metrics**: Latency and throughput for each data type
- **Memory Usage**: In-memory vector storage vs on-disk regular data

#### Health Checks
- **LSM-Tree Health**: SSTable count, compaction status
- **Vector Index Health**: Index count, HNSW graph status
- **Memory Usage**: Vector storage memory consumption
- **Disk Usage**: Total storage consumption

---

## Write-Ahead Log (WAL)

The WAL ensures durability by logging all writes before they are applied to the memtable.

### WAL Format

```
+------------------+
| WAL Header       | (Magic number, version, etc.)
+------------------+
| Record 1         | (Key length, Value length, Key, Value)
+------------------+
| Record 2         | (Key length, Value length, Key, Value)
+------------------+
| ...              |
+------------------+
| WAL Footer       | (Checksum, record count)
+------------------+
```

### Implementation

```rust
pub struct WAL {
    file_path: PathBuf,
    file: Arc<Mutex<File>>,
    record_count: u64,
}

impl WAL {
    pub fn new(data_dir: &str) -> Result<Self, StorageError> {
        let file_path = PathBuf::from(data_dir).join("wal.log");
        let file = File::create(&file_path)?;
        
        Ok(Self {
            file_path,
            file: Arc::new(Mutex::new(file)),
            record_count: 0,
        })
    }

    pub async fn append(&mut self, key: &[u8], value: &[u8]) -> Result<(), StorageError> {
        let record = WALRecord {
            key_len: key.len() as u32,
            value_len: value.len() as u32,
            key: key.to_vec(),
            value: value.to_vec(),
        };

        let mut file = self.file.lock().await;
        file.write_all(&record.serialize()).await?;
        file.flush().await?;
        
        self.record_count += 1;
        Ok(())
    }

    pub async fn replay(&self) -> Result<Vec<(Vec<u8>, Vec<u8>)>, StorageError> {
        let mut file = File::open(&self.file_path).await?;
        let mut records = Vec::new();

        loop {
            match WALRecord::deserialize(&mut file).await {
                Ok(record) => {
                    records.push((record.key, record.value));
                }
                Err(StorageError::EOF) => break,
                Err(e) => return Err(e),
            }
        }

        Ok(records)
    }
}
```

---

## Performance Optimizations

### Memory Management

**Zero-Copy Operations:**
```rust
// Use references instead of copying data
pub fn get_reference(&self, key: &[u8]) -> Option<&[u8]> {
    self.data.get(key).map(|v| v.as_slice())
}
```

**Memory Pooling:**
```rust
pub struct MemoryPool {
    buffers: Vec<Vec<u8>>,
    available: Vec<usize>,
}

impl MemoryPool {
    pub fn get_buffer(&mut self, size: usize) -> Vec<u8> {
        if let Some(&idx) = self.available.last() {
            if self.buffers[idx].capacity() >= size {
                self.available.pop();
                return std::mem::take(&mut self.buffers[idx]);
            }
        }
        
        Vec::with_capacity(size)
    }
}
```

### I/O Optimizations

**Batch Operations:**
```rust
pub async fn batch_write(&mut self, operations: Vec<(Vec<u8>, Vec<u8>)>) -> Result<(), StorageError> {
    let mut batch = Vec::new();
    
    for (key, value) in operations {
        batch.push((key, value));
        
        if batch.len() >= BATCH_SIZE {
            self.flush_batch(&mut batch).await?;
        }
    }
    
    if !batch.is_empty() {
        self.flush_batch(&mut batch).await?;
    }
    
    Ok(())
}
```

**Async I/O:**
```rust
use tokio::fs::File;
use tokio::io::AsyncWriteExt;

pub async fn write_async(&self, data: &[u8]) -> Result<(), StorageError> {
    let mut file = File::create(&self.file_path).await?;
    file.write_all(data).await?;
    file.flush().await?;
    Ok(())
}
```

---

## Error Handling

### Error Types

```rust
#[derive(Debug, thiserror::Error)]
pub enum StorageError {
    #[error("IO error: {0}")]
    Io(#[from] std::io::Error),
    
    #[error("Serialization error: {0}")]
    Serialization(#[from] bincode::Error),
    
    #[error("Invalid dimensions: expected {expected}, got {actual}")]
    InvalidDimensions { expected: usize, actual: usize },
    
    #[error("Key not found: {0}")]
    KeyNotFound(String),
    
    #[error("Corrupted data: {0}")]
    CorruptedData(String),
    
    #[error("End of file")]
    EOF,
}

impl StorageError {
    pub fn is_retryable(&self) -> bool {
        matches!(self, StorageError::Io(_))
    }
}
```

### Error Recovery

```rust
impl LSMTree {
    pub async fn recover_from_crash(&mut self) -> Result<(), StorageError> {
        // Replay WAL
        let wal_records = self.wal.replay().await?;
        
        // Rebuild memtable from WAL
        let mut memtable = Memtable::new();
        for (key, value) in wal_records {
            memtable.insert(key, value);
        }
        
        // Replace current memtable
        *self.memtable.write().await = memtable;
        
        // Verify SSTable integrity
        self.verify_sstables().await?;
        
        Ok(())
    }
}
```

---

## Testing and Validation

### Unit Tests

```rust
#[cfg(test)]
mod tests {
    use super::*;
    use tempfile::tempdir;

    #[tokio::test]
    async fn test_lsm_tree_basic_operations() {
        let temp_dir = tempdir().unwrap();
        let config = StorageConfig {
            data_dir: temp_dir.path().to_str().unwrap().to_string(),
            ..Default::default()
        };

        let mut tree = LSMTree::new(config).await.unwrap();

        // Test write and read
        tree.write(b"key1", b"value1").await.unwrap();
        let value = tree.read(b"key1").await.unwrap();
        assert_eq!(value, Some(b"value1".to_vec()));

        // Test scan
        tree.write(b"key2", b"value2").await.unwrap();
        let results = tree.scan(b"key1", b"key3", Some(10)).await.unwrap();
        assert_eq!(results.len(), 2);

        // Test delete
        tree.delete(b"key1").await.unwrap();
        let value = tree.read(b"key1").await.unwrap();
        assert_eq!(value, None);
    }

    #[tokio::test]
    async fn test_vector_operations() {
        let temp_dir = tempdir().unwrap();
        let config = StorageConfig {
            data_dir: temp_dir.path().to_str().unwrap().to_string(),
            ..Default::default()
        };

        let mut tree = LSMTree::new(config).await.unwrap();

        // Create vector index
        tree.create_vector_index("test_index", 3).await.unwrap();

        // Add vectors
        let vector1 = vec![1.0, 2.0, 3.0];
        let vector2 = vec![4.0, 5.0, 6.0];
        
        tree.add_vector("test_index", b"id1", &vector1).await.unwrap();
        tree.add_vector("test_index", b"id2", &vector2).await.unwrap();

        // Search vectors
        let query_vector = vec![1.0, 2.0, 3.0];
        let results = tree.search_vectors("test_index", &query_vector, 2).await.unwrap();
        
        assert!(!results.is_empty());
        assert_eq!(results[0].0, b"id1");
    }
}
```

### Integration Tests

```rust
#[tokio::test]
async fn test_crash_recovery() {
    let temp_dir = tempdir().unwrap();
    let config = StorageConfig {
        data_dir: temp_dir.path().to_str().unwrap().to_string(),
        ..Default::default()
    };

    // Write some data
    {
        let mut tree = LSMTree::new(config.clone()).await.unwrap();
        tree.write(b"key1", b"value1").await.unwrap();
        tree.write(b"key2", b"value2").await.unwrap();
    }

    // Simulate crash and recovery
    let mut tree = LSMTree::new(config).await.unwrap();
    tree.recover_from_crash().await.unwrap();

    // Verify data is still there
    let value1 = tree.read(b"key1").await.unwrap();
    let value2 = tree.read(b"key2").await.unwrap();
    
    assert_eq!(value1, Some(b"value1".to_vec()));
    assert_eq!(value2, Some(b"value2".to_vec()));
}
```

### Performance Tests

```rust
#[tokio::test]
async fn test_write_performance() {
    let temp_dir = tempdir().unwrap();
    let config = StorageConfig {
        data_dir: temp_dir.path().to_str().unwrap().to_string(),
        ..Default::default()
    };

    let mut tree = LSMTree::new(config).await.unwrap();
    
    let start = std::time::Instant::now();
    
    for i in 0..10000 {
        let key = format!("key_{}", i);
        let value = format!("value_{}", i);
        tree.write(key.as_bytes(), value.as_bytes()).await.unwrap();
    }
    
    let duration = start.elapsed();
    println!("Wrote 10000 records in {:?}", duration);
    println!("Throughput: {:.2} ops/sec", 10000.0 / duration.as_secs_f64());
}
```

---

## Conclusion

The NeuraFind Storage Engine provides a robust, high-performance foundation for the distributed search system. Its LSM-tree architecture ensures efficient writes, while the HNSW vector search implementation enables fast similarity queries. The combination of Rust's performance characteristics with careful design choices results in a storage engine that can handle high-throughput workloads while maintaining low latency.

Key strengths of the implementation:
- **Efficient Writes**: LSM-tree architecture optimized for write-heavy workloads
- **Fast Reads**: Bloom filters and level-based organization reduce read amplification
- **Vector Search**: HNSW algorithm provides logarithmic search complexity
- **Durability**: Write-ahead logging ensures data persistence
- **Concurrency**: Lock-free operations where possible
- **Recovery**: Robust crash recovery mechanisms

The storage engine serves as the foundation for the entire NeuraFind system, providing the reliability and performance needed for production deployments.
