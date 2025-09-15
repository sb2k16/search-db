use std::ffi::{CStr, CString};
use std::os::raw::c_char;
use std::ptr;
use std::sync::Arc;
use tokio::runtime::Runtime;
use tokio::sync::RwLock;

use crate::{StorageEngine, StorageConfig, StorageStats};

/// FFI wrapper for storage engine
pub struct FFIStorageEngine {
    engine: Arc<StorageEngine>,
    runtime: Runtime,
}

impl FFIStorageEngine {
    fn new(config: StorageConfig) -> Result<Self, Box<dyn std::error::Error>> {
        let runtime = Runtime::new()?;
        let engine = runtime.block_on(async {
            StorageEngine::new(config).await
        })?;
        
        Ok(Self {
            engine: Arc::new(engine),
            runtime,
        })
    }
}

/// Create a new storage engine
#[no_mangle]
pub extern "C" fn neurfind_storage_new(data_dir: *const c_char) -> *mut FFIStorageEngine {
    let data_dir = unsafe {
        if data_dir.is_null() {
            return ptr::null_mut();
        }
        match CStr::from_ptr(data_dir).to_str() {
            Ok(s) => s.to_string(),
            Err(_) => return ptr::null_mut(),
        }
    };

    let config = StorageConfig {
        data_dir,
        ..Default::default()
    };

    match FFIStorageEngine::new(config) {
        Ok(engine) => Box::into_raw(Box::new(engine)),
        Err(_) => ptr::null_mut(),
    }
}

/// Write a key-value pair
#[no_mangle]
pub extern "C" fn neurfind_storage_write(
    engine: *mut FFIStorageEngine,
    key: *const c_char,
    key_len: usize,
    value: *const c_char,
    value_len: usize,
) -> i32 {
    if engine.is_null() || key.is_null() || value.is_null() {
        return -1;
    }

    let engine = unsafe { &*engine };
    let key = unsafe { std::slice::from_raw_parts(key as *const u8, key_len) };
    let value = unsafe { std::slice::from_raw_parts(value as *const u8, value_len) };

    match engine.runtime.block_on(async {
        engine.engine.write(key, value).await
    }) {
        Ok(_) => 0,
        Err(_) => -1,
    }
}

/// Read a value by key
#[no_mangle]
pub extern "C" fn neurfind_storage_read(
    engine: *mut FFIStorageEngine,
    key: *const c_char,
    key_len: usize,
    value: *mut *mut c_char,
    value_len: *mut usize,
) -> i32 {
    if engine.is_null() || key.is_null() || value.is_null() || value_len.is_null() {
        return -1;
    }

    let engine = unsafe { &*engine };
    let key = unsafe { std::slice::from_raw_parts(key as *const u8, key_len) };

    match engine.runtime.block_on(async {
        engine.engine.read(key).await
    }) {
        Ok(Some(val)) => {
            unsafe {
                *value_len = val.len();
                *value = libc::malloc(val.len() + 1) as *mut c_char;
                if !(*value).is_null() {
                    std::ptr::copy_nonoverlapping(val.as_ptr(), *value as *mut u8, val.len());
                    *(*value).add(val.len()) = 0; // null terminator
                }
            }
            0
        }
        Ok(None) => 1, // Not found
        Err(_) => -1,
    }
}

/// Delete a key
#[no_mangle]
pub extern "C" fn neurfind_storage_delete(
    engine: *mut FFIStorageEngine,
    key: *const c_char,
    key_len: usize,
) -> i32 {
    if engine.is_null() || key.is_null() {
        return -1;
    }

    let engine = unsafe { &*engine };
    let key = unsafe { std::slice::from_raw_parts(key as *const u8, key_len) };

    match engine.runtime.block_on(async {
        engine.engine.delete(key).await
    }) {
        Ok(_) => 0,
        Err(_) => -1,
    }
}

/// Create a vector index
#[no_mangle]
pub extern "C" fn neurfind_storage_create_vector_index(
    engine: *mut FFIStorageEngine,
    index_name: *const c_char,
    dimensions: usize,
) -> i32 {
    if engine.is_null() || index_name.is_null() {
        return -1;
    }

    let engine = unsafe { &*engine };
    let index_name = unsafe {
        match CStr::from_ptr(index_name).to_str() {
            Ok(s) => s,
            Err(_) => return -1,
        }
    };

    match engine.runtime.block_on(async {
        engine.engine.create_vector_index(index_name, dimensions).await
    }) {
        Ok(_) => 0,
        Err(_) => -1,
    }
}

/// Add a vector to an index
#[no_mangle]
pub extern "C" fn neurfind_storage_add_vector(
    engine: *mut FFIStorageEngine,
    index_name: *const c_char,
    id: *const c_char,
    id_len: usize,
    vector: *const f32,
    vector_len: usize,
) -> i32 {
    if engine.is_null() || index_name.is_null() || id.is_null() || vector.is_null() {
        return -1;
    }

    let engine = unsafe { &*engine };
    let index_name = unsafe {
        match CStr::from_ptr(index_name).to_str() {
            Ok(s) => s,
            Err(_) => return -1,
        }
    };
    let id = unsafe { std::slice::from_raw_parts(id as *const u8, id_len) };
    let vector = unsafe { std::slice::from_raw_parts(vector, vector_len) };

    match engine.runtime.block_on(async {
        engine.engine.add_vector(index_name, id, vector).await
    }) {
        Ok(_) => 0,
        Err(_) => -1,
    }
}

/// Search vectors
#[no_mangle]
pub extern "C" fn neurfind_storage_search_vectors(
    engine: *mut FFIStorageEngine,
    index_name: *const c_char,
    query_vector: *const f32,
    query_vector_len: usize,
    k: usize,
    results: *mut *mut VectorSearchResult,
    results_len: *mut usize,
) -> i32 {
    if engine.is_null() || index_name.is_null() || query_vector.is_null() || results.is_null() || results_len.is_null() {
        return -1;
    }

    let engine = unsafe { &*engine };
    let index_name = unsafe {
        match CStr::from_ptr(index_name).to_str() {
            Ok(s) => s,
            Err(_) => return -1,
        }
    };
    let query_vector = unsafe { std::slice::from_raw_parts(query_vector, query_vector_len) };

    match engine.runtime.block_on(async {
        engine.engine.search_vectors(index_name, query_vector, k).await
    }) {
        Ok(search_results) => {
            unsafe {
                *results_len = search_results.len();
                if !search_results.is_empty() {
                    *results = libc::malloc(std::mem::size_of::<VectorSearchResult>() * search_results.len()) as *mut VectorSearchResult;
                    if !(*results).is_null() {
                        for (i, (id, score)) in search_results.into_iter().enumerate() {
                            let result = &mut *(*results).add(i);
                            result.id = libc::malloc(id.len() + 1) as *mut c_char;
                            if !result.id.is_null() {
                                std::ptr::copy_nonoverlapping(id.as_ptr(), result.id as *mut u8, id.len());
                                *result.id.add(id.len()) = 0; // null terminator
                            }
                            result.id_len = id.len();
                            result.score = score;
                        }
                    }
                }
            }
            0
        }
        Err(_) => -1,
    }
}

/// Get storage statistics
#[no_mangle]
pub extern "C" fn neurfind_storage_get_stats(
    engine: *mut FFIStorageEngine,
    stats: *mut StorageStatsFFI,
) -> i32 {
    if engine.is_null() || stats.is_null() {
        return -1;
    }

    let engine = unsafe { &*engine };
    let stats_rust = match engine.runtime.block_on(async {
        engine.engine.get_stats().await
    }) {
        Ok(stats) => stats,
        Err(_) => return -1,
    };

    unsafe {
        *stats = StorageStatsFFI {
            total_size_bytes: stats_rust.total_size_bytes,
            key_count: stats_rust.key_count,
            sstable_count: stats_rust.sstable_count,
            memtable_size: stats_rust.memtable_size,
        };
    }

    0
}

/// Compact the storage
#[no_mangle]
pub extern "C" fn neurfind_storage_compact(engine: *mut FFIStorageEngine) -> i32 {
    if engine.is_null() {
        return -1;
    }

    let engine = unsafe { &*engine };

    match engine.runtime.block_on(async {
        engine.engine.compact().await
    }) {
        Ok(_) => 0,
        Err(_) => -1,
    }
}

/// Close the storage engine
#[no_mangle]
pub extern "C" fn neurfind_storage_close(engine: *mut FFIStorageEngine) -> i32 {
    if engine.is_null() {
        return -1;
    }

    let engine = unsafe { Box::from_raw(engine) };

    match engine.runtime.block_on(async {
        engine.engine.close().await
    }) {
        Ok(_) => 0,
        Err(_) => -1,
    }
}

/// Free memory allocated by FFI functions
#[no_mangle]
pub extern "C" fn neurfind_storage_free_string(ptr: *mut c_char) {
    if !ptr.is_null() {
        unsafe {
            libc::free(ptr as *mut libc::c_void);
        }
    }
}

/// Free vector search results
#[no_mangle]
pub extern "C" fn neurfind_storage_free_vector_results(
    results: *mut VectorSearchResult,
    results_len: usize,
) {
    if !results.is_null() {
        unsafe {
            for i in 0..results_len {
                let result = &*results.add(i);
                if !result.id.is_null() {
                    libc::free(result.id as *mut libc::c_void);
                }
            }
            libc::free(results as *mut libc::c_void);
        }
    }
}

/// FFI structs
#[repr(C)]
pub struct VectorSearchResult {
    pub id: *mut c_char,
    pub id_len: usize,
    pub score: f32,
}

#[repr(C)]
pub struct StorageStatsFFI {
    pub total_size_bytes: u64,
    pub key_count: u64,
    pub sstable_count: u32,
    pub memtable_size: u32,
}

#[cfg(test)]
mod tests {
    use super::*;
    use tempfile::tempdir;

    #[test]
    fn test_ffi_storage_creation() {
        let temp_dir = tempdir().unwrap();
        let data_dir = CString::new(temp_dir.path().to_str().unwrap()).unwrap();

        let engine = neurfind_storage_new(data_dir.as_ptr());
        assert!(!engine.is_null());

        neurfind_storage_close(engine);
    }

    #[test]
    fn test_ffi_write_read() {
        let temp_dir = tempdir().unwrap();
        let data_dir = CString::new(temp_dir.path().to_str().unwrap()).unwrap();

        let engine = neurfind_storage_new(data_dir.as_ptr());
        assert!(!engine.is_null());

        let key = b"test_key";
        let value = b"test_value";

        let write_result = neurfind_storage_write(
            engine,
            key.as_ptr() as *const c_char,
            key.len(),
            value.as_ptr() as *const c_char,
            value.len(),
        );
        assert_eq!(write_result, 0);

        let mut result_value: *mut c_char = ptr::null_mut();
        let mut result_len: usize = 0;

        let read_result = neurfind_storage_read(
            engine,
            key.as_ptr() as *const c_char,
            key.len(),
            &mut result_value,
            &mut result_len,
        );
        assert_eq!(read_result, 0);
        assert_eq!(result_len, value.len());

        unsafe {
            let result_slice = std::slice::from_raw_parts(result_value as *const u8, result_len);
            assert_eq!(result_slice, value);
            neurfind_storage_free_string(result_value);
        }

        neurfind_storage_close(engine);
    }
} 