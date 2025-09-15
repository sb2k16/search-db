use std::collections::BTreeMap;
use tracing::debug;

/// MemTable for in-memory storage
pub struct MemTable {
    data: BTreeMap<Vec<u8>, Vec<u8>>,
    size_limit: usize,
    current_size: usize,
}

impl MemTable {
    /// Create a new memtable
    pub fn new(size_limit: usize) -> Self {
        Self {
            data: BTreeMap::new(),
            size_limit,
            current_size: 0,
        }
    }

    /// Put a key-value pair
    pub fn put(&mut self, key: Vec<u8>, value: Vec<u8>) {
        let key_size = key.len();
        let value_size = value.len();
        
        // Remove old value size if key exists
        if let Some(old_value) = self.data.get(&key) {
            self.current_size -= old_value.len();
        }
        
        // Add new value
        self.data.insert(key, value);
        self.current_size += value_size;
        
        debug!("MemTable put: key_size={}, value_size={}, total_size={}", 
               key_size, value_size, self.current_size);
    }

    /// Get a value by key
    pub fn get(&self, key: &[u8]) -> Option<&Vec<u8>> {
        self.data.get(key)
    }

    /// Check if key exists
    pub fn contains_key(&self, key: &[u8]) -> bool {
        self.data.contains_key(key)
    }

    /// Remove a key
    pub fn remove(&mut self, key: &[u8]) -> Option<Vec<u8>> {
        if let Some(value) = self.data.remove(key) {
            self.current_size -= value.len();
            Some(value)
        } else {
            None
        }
    }

    /// Get current size in bytes
    pub fn size(&self) -> usize {
        self.current_size
    }

    /// Check if memtable is full
    pub fn is_full(&self) -> bool {
        self.current_size >= self.size_limit
    }

    /// Get all key-value pairs
    pub fn get_all(&self) -> Vec<(Vec<u8>, Vec<u8>)> {
        self.data.iter().map(|(k, v)| (k.clone(), v.clone())).collect()
    }

    /// Clear all data
    pub fn clear(&mut self) {
        self.data.clear();
        self.current_size = 0;
    }

    /// Scan key-value pairs in a range
    pub fn scan(&self, start_key: &[u8], end_key: &[u8]) -> Vec<(Vec<u8>, Vec<u8>)> {
        let mut results = Vec::new();
        
        for (key, value) in self.data.range(start_key..=end_key) {
            results.push((key.clone(), value.clone()));
        }
        
        results
    }

    /// Get approximate memory usage
    pub fn memory_usage(&self) -> usize {
        let mut usage = 0;
        
        for (key, value) in &self.data {
            usage += key.len() + value.len();
        }
        
        usage
    }

    /// Get number of entries
    pub fn len(&self) -> usize {
        self.data.len()
    }

    /// Check if empty
    pub fn is_empty(&self) -> bool {
        self.data.is_empty()
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn test_memtable_basic_operations() {
        let mut memtable = MemTable::new(1024);

        // Test put and get
        memtable.put(b"key1".to_vec(), b"value1".to_vec());
        assert_eq!(memtable.get(b"key1"), Some(&b"value1".to_vec()));

        // Test update
        memtable.put(b"key1".to_vec(), b"value2".to_vec());
        assert_eq!(memtable.get(b"key1"), Some(&b"value2".to_vec()));

        // Test remove
        let removed = memtable.remove(b"key1");
        assert_eq!(removed, Some(b"value2".to_vec()));
        assert_eq!(memtable.get(b"key1"), None);
    }

    #[test]
    fn test_memtable_scan() {
        let mut memtable = MemTable::new(1024);

        memtable.put(b"key1".to_vec(), b"value1".to_vec());
        memtable.put(b"key2".to_vec(), b"value2".to_vec());
        memtable.put(b"key3".to_vec(), b"value3".to_vec());

        let results = memtable.scan(b"key1", b"key2");
        assert_eq!(results.len(), 2);
        assert_eq!(results[0].0, b"key1");
        assert_eq!(results[1].0, b"key2");
    }

    #[test]
    fn test_memtable_size_tracking() {
        let mut memtable = MemTable::new(100);

        memtable.put(b"key1".to_vec(), b"value1".to_vec());
        assert_eq!(memtable.size(), 6); // "value1".len()

        memtable.put(b"key1".to_vec(), b"longer_value".to_vec());
        assert_eq!(memtable.size(), 12); // "longer_value".len()

        memtable.remove(b"key1");
        assert_eq!(memtable.size(), 0);
    }

    #[test]
    fn test_memtable_clear() {
        let mut memtable = MemTable::new(1024);

        memtable.put(b"key1".to_vec(), b"value1".to_vec());
        memtable.put(b"key2".to_vec(), b"value2".to_vec());

        assert_eq!(memtable.len(), 2);
        assert!(!memtable.is_empty());

        memtable.clear();

        assert_eq!(memtable.len(), 0);
        assert!(memtable.is_empty());
        assert_eq!(memtable.size(), 0);
    }
} 