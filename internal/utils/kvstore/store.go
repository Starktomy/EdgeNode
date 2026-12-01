// Copyright 2024 GoEdge CDN goedge.cdn@gmail.com. All rights reserved. Official site: https://goedge.cloud .

package kvstore

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/TeaOSLab/EdgeNode/internal/events"
	"github.com/TeaOSLab/EdgeNode/internal/remotelogs"
	fsutils "github.com/TeaOSLab/EdgeNode/internal/utils/fs"
	memutils "github.com/TeaOSLab/EdgeNode/internal/utils/mem"
	"github.com/cockroachdb/pebble"
	"github.com/iwind/TeaGo/Tea"
)

const StoreSuffix = ".store"

type Store struct {
	name string

	path   string
	rawDB  *pebble.DB
	locker *fsutils.Locker

	isClosed bool

	dbs []*DB

	mu sync.Mutex
}

// NewStore create store with name
func NewStore(storeName string) (*Store, error) {
	if !IsValidName(storeName) {
		return nil, errors.New("invalid store name '" + storeName + "'")
	}

	var path = Tea.Root + "/data/stores/" + storeName + StoreSuffix
	_, err := os.Stat(path)
	if err != nil && os.IsNotExist(err) {
		_ = os.MkdirAll(path, 0777)
	}

	return &Store{
		name:   storeName,
		path:   path,
		locker: fsutils.NewLocker(path + "/.fs"),
	}, nil
}

// NewStoreWithPath create store with path
func NewStoreWithPath(path string) (*Store, error) {
	if !strings.HasSuffix(path, ".store") {
		return nil, errors.New("store path must contains a '.store' suffix")
	}

	_, err := os.Stat(path)
	if err != nil && os.IsNotExist(err) {
		_ = os.MkdirAll(path, 0777)
	}

	var storeName = filepath.Base(path)
	storeName = strings.TrimSuffix(storeName, ".store")

	if !IsValidName(storeName) {
		return nil, errors.New("invalid store name '" + storeName + "'")
	}

	return &Store{
		name:   storeName,
		path:   path,
		locker: fsutils.NewLocker(path + "/.fs"),
	}, nil
}

func OpenStore(storeName string) (*Store, error) {
	store, err := NewStore(storeName)
	if err != nil {
		return nil, err
	}
	err = store.Open()
	if err != nil {
		return nil, err
	}

	return store, nil
}

func OpenStoreDir(dir string, storeName string) (*Store, error) {
	if !IsValidName(storeName) {
		return nil, errors.New("invalid store name '" + storeName + "'")
	}

	var path = strings.TrimSuffix(dir, "/") + "/" + storeName + StoreSuffix
	_, err := os.Stat(path)
	if err != nil && os.IsNotExist(err) {
		_ = os.MkdirAll(path, 0777)
	}

	var store = &Store{
		name:   storeName,
		path:   path,
		locker: fsutils.NewLocker(path + "/.fs"),
	}

	err = store.Open()
	if err != nil {
		return nil, err
	}
	return store, nil
}

var storeOnce = &sync.Once{}
var defaultSore *Store

func DefaultStore() (*Store, error) {
	if defaultSore != nil {
		return defaultSore, nil
	}

	var resultErr error
	storeOnce.Do(func() {
		store, err := NewStore("default")
		if err != nil {
			resultErr = fmt.Errorf("create default store failed: %w", err)
			remotelogs.Error("KV", resultErr.Error())
			return
		}
		err = store.Open()
		if err != nil {
			resultErr = fmt.Errorf("open default store failed: %w", err)
			remotelogs.Error("KV", resultErr.Error())
			return
		}
		defaultSore = store
	})

	return defaultSore, resultErr
}

func (this *Store) Path() string {
	return this.path
}

func (this *Store) Open() error {
	err := this.locker.Lock()
	if err != nil {
		return err
	}

	var opt = &pebble.Options{
		Logger: NewLogger(),
		Cache:  sharedBlockCache(),
	}

	if fsutils.DiskIsFast() {
		opt.BytesPerSync = 1 << 20
	}

	if size := memTableBytes(memutils.SystemMemoryBytes()); size > 0 {
		opt.MemTableSize = size
	}

	rawDB, err := pebble.Open(this.path, opt)
	if err != nil {
		return err
	}
	this.rawDB = rawDB

	// events
	events.OnClose(func() {
		_ = this.Close()
	})

	return nil
}

var sharedCacheOnce sync.Once
var sharedCache *pebble.Cache

// sharedBlockCache returns the one block cache used by every store in the process.
// Pebble's default is a private 8 MB cache per DB, allocated with C malloc outside the
// Go heap, so GOMEMLIMIT cannot see or bound it; a node with one disk-cache policy opens
// 11 stores (10 index shards + default), i.e. ~88 MB of invisible cache. One cache sized
// from the memory budget bounds that and lets busy stores use what idle ones would pin.
func sharedBlockCache() *pebble.Cache {
	sharedCacheOnce.Do(func() {
		sharedCache = pebble.NewCache(blockCacheBytes(memutils.SystemMemoryBytes()))
	})
	return sharedCache
}

func blockCacheBytes(budget uint64) int64 {
	const minSize, maxSize = 4 << 20, 256 << 20
	if budget == 0 {
		return 8 << 20
	}
	var size = int64(budget / 32)
	if size < minSize {
		return minSize
	}
	if size > maxSize {
		return maxSize
	}
	return size
}

// memTableBytes returns the memtable size for a store, or 0 for pebble's default (4 MB).
// Memtables are also C-allocated and each store may hold two, so a sub-GiB budget uses
// 1 MB; larger budgets keep the previous sizing.
func memTableBytes(budget uint64) uint64 {
	if budget > 0 && budget < 1<<30 {
		return 1 << 20
	}
	var memoryMB = int(budget>>30) * 2
	if memoryMB > 256 {
		memoryMB = 256
	}
	if memoryMB > 4 {
		return uint64(memoryMB) << 20
	}
	return 0
}

func (this *Store) Set(keyBytes []byte, valueBytes []byte) error {
	return this.rawDB.Set(keyBytes, valueBytes, DefaultWriteOptions)
}

func (this *Store) Get(keyBytes []byte) (valueBytes []byte, closer io.Closer, err error) {
	return this.rawDB.Get(keyBytes)
}

func (this *Store) Delete(keyBytes []byte) error {
	return this.rawDB.Delete(keyBytes, DefaultWriteOptions)
}

func (this *Store) NewDB(dbName string) (*DB, error) {
	this.mu.Lock()
	defer this.mu.Unlock()

	// check existence
	for _, db := range this.dbs {
		if db.name == dbName {
			return db, nil
		}
	}

	// create new
	db, err := NewDB(this, dbName)
	if err != nil {
		return nil, err
	}

	this.dbs = append(this.dbs, db)
	return db, nil
}

func (this *Store) RawDB() *pebble.DB {
	return this.rawDB
}

func (this *Store) Flush() error {
	return this.rawDB.Flush()
}

func (this *Store) Close() error {
	if this.isClosed {
		return nil
	}

	_ = this.locker.Release()

	this.mu.Lock()
	var lastErr error
	for _, db := range this.dbs {
		err := db.Close()
		if err != nil {
			lastErr = err
		}
	}

	this.mu.Unlock()

	if this.rawDB != nil {
		this.isClosed = true
		err := this.rawDB.Close()
		if err != nil {
			return err
		}
	}

	return lastErr
}

func (this *Store) IsClosed() bool {
	return this.isClosed
}
