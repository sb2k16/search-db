use std::collections::HashMap;
use std::path::Path;
use tracing::{debug, info};

use crate::error::{StorageError, StorageResult};

/// Vector index manager
pub struct VectorIndexManager {
    data_dir: String,
    indices: HashMap<String, HNSWIndex>,
}

/// HNSW vector index
struct HNSWIndex {
    dimensions: usize,
    max_connections: usize,
    ef_construction: usize,
    ef_search: usize,
    vectors: HashMap<Vec<u8>, Vec<f32>>,
    hnsw: Option<hnsw::Hnsw<f32, euclidean::Euclidean>>,
}

impl VectorIndexManager {
    /// Create a new vector index manager
    pub fn new(data_dir: &str) -> StorageResult<Self> {
        Ok(Self {
            data_dir: data_dir.to_string(),
            indices: HashMap::new(),
        })
    }

    /// Create a new vector index
    pub async fn create_index(&mut self, index_name: &str, dimensions: usize) -> StorageResult<()> {
        info!("Creating vector index: {} with {} dimensions", index_name, dimensions);

        if self.indices.contains_key(index_name) {
            return Err(StorageError::Configuration(format!("Index {} already exists", index_name)));
        }

        let index = HNSWIndex::new(dimensions)?;
        self.indices.insert(index_name.to_string(), index);

        info!("Vector index created successfully: {}", index_name);
        Ok(())
    }

    /// Add a vector to an index
    pub async fn add_vector(&mut self, index_name: &str, id: &[u8], vector: &[f32]) -> StorageResult<()> {
        debug!("Adding vector to index: {}", index_name);

        let index = self.indices.get_mut(index_name)
            .ok_or_else(|| StorageError::IndexNotFound(index_name.to_string()))?;

        index.add_vector(id, vector).await
    }

    /// Search vectors
    pub async fn search(
        &self,
        index_name: &str,
        query_vector: &[f32],
        k: usize,
    ) -> StorageResult<Vec<(Vec<u8>, f32)>> {
        debug!("Searching vectors in index: {} with k={}", index_name, k);

        let index = self.indices.get(index_name)
            .ok_or_else(|| StorageError::IndexNotFound(index_name.to_string()))?;

        index.search(query_vector, k).await
    }

    /// Create a snapshot
    pub async fn create_snapshot(&self, snapshot_path: &str) -> StorageResult<()> {
        info!("Creating vector index snapshot at: {}", snapshot_path);

        let indices_dir = format!("{}/vector_indices", snapshot_path);
        std::fs::create_dir_all(&indices_dir)?;

        for (index_name, index) in &self.indices {
            let index_path = format!("{}/{}.idx", indices_dir, index_name);
            index.save_to_file(&index_path).await?;
        }

        info!("Vector index snapshot created successfully");
        Ok(())
    }

    /// Restore from a snapshot
    pub async fn restore_snapshot(&mut self, snapshot_path: &str) -> StorageResult<()> {
        info!("Restoring vector indices from snapshot: {}", snapshot_path);

        let indices_dir = format!("{}/vector_indices", snapshot_path);
        if !Path::new(&indices_dir).exists() {
            return Ok(()); // No vector indices to restore
        }

        for entry in std::fs::read_dir(&indices_dir)? {
            let entry = entry?;
            let path = entry.path();
            if path.extension().and_then(|s| s.to_str()) == Some("idx") {
                let index_name = path.file_stem()
                    .and_then(|s| s.to_str())
                    .ok_or_else(|| StorageError::Configuration("Invalid index filename".to_string()))?;

                let index = HNSWIndex::load_from_file(&path).await?;
                self.indices.insert(index_name.to_string(), index);
            }
        }

        info!("Vector indices restored successfully");
        Ok(())
    }

    /// Close all indices
    pub async fn close(&mut self) -> StorageResult<()> {
        info!("Closing vector indices");

        for (index_name, index) in &mut self.indices {
            index.save_to_file(&format!("{}/vector_indices/{}.idx", self.data_dir, index_name)).await?;
        }

        info!("Vector indices closed successfully");
        Ok(())
    }
}

impl HNSWIndex {
    /// Create a new HNSW index
    fn new(dimensions: usize) -> StorageResult<Self> {
        Ok(Self {
            dimensions,
            max_connections: 16,
            ef_construction: 200,
            ef_search: 50,
            vectors: HashMap::new(),
            hnsw: None,
        })
    }

    /// Add a vector to the index
    async fn add_vector(&mut self, id: &[u8], vector: &[f32]) -> StorageResult<()> {
        if vector.len() != self.dimensions {
            return Err(StorageError::InvalidVectorDimensions {
                expected: self.dimensions,
                actual: vector.len(),
            });
        }

        // Store vector
        self.vectors.insert(id.to_vec(), vector.to_vec());

        // Add to HNSW index
        if let Some(hnsw) = &mut self.hnsw {
            hnsw.insert(vector, id.to_vec());
        } else {
            // Create HNSW index if it doesn't exist
            let mut hnsw = hnsw::Hnsw::new(
                euclidean::Euclidean,
                self.max_connections,
                self.ef_construction,
            );
            hnsw.insert(vector, id.to_vec());
            self.hnsw = Some(hnsw);
        }

        Ok(())
    }

    /// Search for similar vectors
    async fn search(&self, query_vector: &[f32], k: usize) -> StorageResult<Vec<(Vec<u8>, f32)>> {
        if query_vector.len() != self.dimensions {
            return Err(StorageError::InvalidVectorDimensions {
                expected: self.dimensions,
                actual: query_vector.len(),
            });
        }

        if let Some(hnsw) = &self.hnsw {
            let results = hnsw.search(query_vector, k, self.ef_search);
            let mut search_results = Vec::new();

            for (id, distance) in results {
                // Convert distance to similarity score (1 / (1 + distance))
                let similarity = 1.0 / (1.0 + distance);
                search_results.push((id, similarity));
            }

            Ok(search_results)
        } else {
            // Fallback to linear search if HNSW is not available
            self.linear_search(query_vector, k)
        }
    }

    /// Linear search fallback
    fn linear_search(&self, query_vector: &[f32], k: usize) -> StorageResult<Vec<(Vec<u8>, f32)>> {
        let mut results = Vec::new();

        for (id, vector) in &self.vectors {
            let similarity = cosine_similarity(query_vector, vector);
            results.push((id.clone(), similarity));
        }

        // Sort by similarity (descending) and take top k
        results.sort_by(|a, b| b.1.partial_cmp(&a.1).unwrap_or(std::cmp::Ordering::Equal));
        results.truncate(k);

        Ok(results)
    }

    /// Save index to file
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

    /// Load index from file
    async fn load_from_file(file_path: &Path) -> StorageResult<Self> {
        let bytes = std::fs::read(file_path)?;
        let data: IndexData = bincode::deserialize(&bytes)?;

        let mut index = Self {
            dimensions: data.dimensions,
            max_connections: data.max_connections,
            ef_construction: data.ef_construction,
            ef_search: data.ef_search,
            vectors: data.vectors,
            hnsw: None,
        };

        // Rebuild HNSW index from vectors
        if !index.vectors.is_empty() {
            let mut hnsw = hnsw::Hnsw::new(
                euclidean::Euclidean,
                index.max_connections,
                index.ef_construction,
            );

            for (id, vector) in &index.vectors {
                hnsw.insert(vector, id.clone());
            }

            index.hnsw = Some(hnsw);
        }

        Ok(index)
    }
}

/// Index data for serialization
#[derive(Debug, serde::Serialize, serde::Deserialize)]
struct IndexData {
    dimensions: usize,
    max_connections: usize,
    ef_construction: usize,
    ef_search: usize,
    vectors: HashMap<Vec<u8>, Vec<f32>>,
}

/// Calculate cosine similarity between two vectors
fn cosine_similarity(a: &[f32], b: &[f32]) -> f32 {
    if a.len() != b.len() {
        return 0.0;
    }

    let mut dot_product = 0.0;
    let mut norm_a = 0.0;
    let mut norm_b = 0.0;

    for i in 0..a.len() {
        dot_product += a[i] * b[i];
        norm_a += a[i] * a[i];
        norm_b += b[i] * b[i];
    }

    if norm_a == 0.0 || norm_b == 0.0 {
        return 0.0;
    }

    dot_product / (norm_a.sqrt() * norm_b.sqrt())
}

#[cfg(test)]
mod tests {
    use super::*;
    use tempfile::tempdir;

    #[tokio::test]
    async fn test_vector_index_creation() {
        let temp_dir = tempdir().unwrap();
        let data_dir = temp_dir.path().to_str().unwrap();

        let mut manager = VectorIndexManager::new(data_dir).unwrap();
        manager.create_index("test_index", 3).await.unwrap();

        assert!(manager.indices.contains_key("test_index"));
    }

    #[tokio::test]
    async fn test_vector_operations() {
        let temp_dir = tempdir().unwrap();
        let data_dir = temp_dir.path().to_str().unwrap();

        let mut manager = VectorIndexManager::new(data_dir).unwrap();
        manager.create_index("test_index", 3).await.unwrap();

        // Add vectors
        let vector1 = vec![1.0, 2.0, 3.0];
        let vector2 = vec![4.0, 5.0, 6.0];
        let vector3 = vec![1.1, 2.1, 3.1]; // Similar to vector1

        manager.add_vector("test_index", b"id1", &vector1).await.unwrap();
        manager.add_vector("test_index", b"id2", &vector2).await.unwrap();
        manager.add_vector("test_index", b"id3", &vector3).await.unwrap();

        // Search
        let query_vector = vec![1.0, 2.0, 3.0];
        let results = manager.search("test_index", &query_vector, 2).await.unwrap();

        assert!(!results.is_empty());
        assert_eq!(results.len(), 2);

        // The most similar should be id1 (exact match) or id3 (very similar)
        let top_result = &results[0];
        assert!(top_result.0 == b"id1" || top_result.0 == b"id3");
    }

    #[test]
    fn test_cosine_similarity() {
        let a = vec![1.0, 0.0, 0.0];
        let b = vec![1.0, 0.0, 0.0];
        let c = vec![0.0, 1.0, 0.0];

        assert!((cosine_similarity(&a, &b) - 1.0).abs() < 0.001);
        assert!((cosine_similarity(&a, &c) - 0.0).abs() < 0.001);
    }
} 