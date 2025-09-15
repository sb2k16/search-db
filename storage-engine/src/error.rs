use thiserror::Error;

/// Storage engine error types
#[derive(Error, Debug)]
pub enum StorageError {
    #[error("IO error: {0}")]
    Io(#[from] std::io::Error),

    #[error("Serialization error: {0}")]
    Serialization(#[from] bincode::Error),

    #[error("JSON error: {0}")]
    Json(#[from] serde_json::Error),

    #[error("Key not found: {0}")]
    KeyNotFound(String),

    #[error("Index not found: {0}")]
    IndexNotFound(String),

    #[error("Invalid vector dimensions: expected {expected}, got {actual}")]
    InvalidVectorDimensions { expected: usize, actual: usize },

    #[error("Vector index error: {0}")]
    VectorIndex(String),

    #[error("Compaction error: {0}")]
    Compaction(String),

    #[error("Snapshot error: {0}")]
    Snapshot(String),

    #[error("Configuration error: {0}")]
    Configuration(String),

    #[error("Concurrent access error: {0}")]
    ConcurrentAccess(String),

    #[error("Storage full: {0}")]
    StorageFull(String),

    #[error("Corrupted data: {0}")]
    CorruptedData(String),

    #[error("Not implemented: {0}")]
    NotImplemented(String),

    #[error("Unknown error: {0}")]
    Unknown(String),
}

impl StorageError {
    /// Check if the error is recoverable
    pub fn is_recoverable(&self) -> bool {
        matches!(
            self,
            StorageError::Io(_) | StorageError::ConcurrentAccess(_) | StorageError::StorageFull(_)
        )
    }

    /// Check if the error is a "not found" error
    pub fn is_not_found(&self) -> bool {
        matches!(self, StorageError::KeyNotFound(_) | StorageError::IndexNotFound(_))
    }
}

/// Result type for storage operations
pub type StorageResult<T> = Result<T, StorageError>;

/// Storage operation result
#[derive(Debug, Clone)]
pub struct OperationResult {
    pub success: bool,
    pub error: Option<String>,
    pub metadata: std::collections::HashMap<String, String>,
}

impl OperationResult {
    pub fn success() -> Self {
        Self {
            success: true,
            error: None,
            metadata: std::collections::HashMap::new(),
        }
    }

    pub fn error(error: impl Into<String>) -> Self {
        Self {
            success: false,
            error: Some(error.into()),
            metadata: std::collections::HashMap::new(),
        }
    }

    pub fn with_metadata(mut self, key: impl Into<String>, value: impl Into<String>) -> Self {
        self.metadata.insert(key.into(), value.into());
        self
    }
} 