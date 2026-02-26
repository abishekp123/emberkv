package emberkv

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"syscall"
)

const (
	magicBytes       = "EMBK"
	legacyVersion    = 1
	versionByte      = 2
	opSet            = 1
	opDelete         = 2
	legacyHeaderSize = 20
	headerSize       = 24
	maxKeyBytes      = 1 << 20
	maxValueBytes    = 1 << 20
	maxEntryBytes    = 1 << 20
)

var (
	ErrClosed        = errors.New("emberkv: closed")
	ErrLocked        = errors.New("emberkv: database is locked")
	ErrInvalidKey    = errors.New("emberkv: invalid key")
	ErrInvalidValue  = errors.New("emberkv: invalid value")
	ErrInvalidRecord = errors.New("emberkv: invalid record")
	ErrKeyTooLarge   = errors.New("emberkv: key too large")
	ErrValueTooLarge = errors.New("emberkv: value too large")
	ErrEntryTooLarge = errors.New("emberkv: entry too large")
	ErrNeedsRecovery = errors.New("emberkv: uncertain storage state; close and reopen required")
)

// Keep filesystem dependencies per DB so failure tests do not change global state.
type logFile interface {
	Stat() (os.FileInfo, error)
	Write([]byte) (int, error)
	Sync() error
	Truncate(int64) error
	Close() error
}

type fileOps struct {
	openFile func(string, int, os.FileMode) (logFile, error)
	rename   func(string, string) error
	remove   func(string) error
	syncDir  func(string) error
}

func defaultFileOps() fileOps {
	return fileOps{
		openFile: func(path string, flags int, mode os.FileMode) (logFile, error) {
			return os.OpenFile(path, flags, mode)
		},
		rename: os.Rename, remove: os.Remove, syncDir: syncDir,
	}
}

// DB is a persistent key-value store backed by an append-only log.
// Its methods are safe for concurrent calls; only one DB may own a directory.
type DB struct {
	mu       sync.Mutex
	dir      string
	logPath  string
	log      logFile
	lockFile *os.File
	closed   bool
	fault    error
	fs       fileOps
	index    map[string][]byte
}

// Open creates or reopens a database rooted at directory. It repairs incomplete
// trailing records and rejects complete corruption with ErrInvalidRecord.
func Open(directory string) (*DB, error) {
	return openWithFileOps(directory, defaultFileOps())
}

// The private entry point lets tests exercise Open's cleanup on filesystem errors.
func openWithFileOps(directory string, fs fileOps) (*DB, error) {
	if directory == "" {
		return nil, errors.New("emberkv: directory is required")
	}
	if err := makeDurableDir(directory); err != nil {
		return nil, fmt.Errorf("create dir: %w", err)
	}

	lockPath := filepath.Join(directory, "emberkv.lock")
	lockFile, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open lock: %w", err)
	}
	if err := syscall.Flock(int(lockFile.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lockFile.Close()
		return nil, ErrLocked
	}

	logPath := filepath.Join(directory, "emberkv.log")
	if _, statErr := os.Stat(logPath); statErr != nil {
		if !os.IsNotExist(statErr) {
			lockFile.Close()
			return nil, fmt.Errorf("inspect active log: %w", statErr)
		}
		backupPath := logPath + ".bak"
		if _, backupErr := os.Stat(backupPath); backupErr == nil {
			if err := os.Rename(backupPath, logPath); err != nil {
				lockFile.Close()
				return nil, fmt.Errorf("restore backup: %w", err)
			}
		} else if !os.IsNotExist(backupErr) {
			lockFile.Close()
			return nil, fmt.Errorf("inspect backup: %w", backupErr)
		}
	}

	logFile, err := fs.openFile(logPath, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o644)
	if err != nil {
		lockFile.Close()
		return nil, fmt.Errorf("open log: %w", err)
	}

	db := &DB{
		dir:      directory,
		logPath:  logPath,
		log:      logFile,
		lockFile: lockFile,
		index:    make(map[string][]byte),
		fs:       fs,
	}
	if err := db.rebuildIndex(); err != nil {
		_ = db.Close()
		return nil, err
	}
	// Persist newly created log entries and any restored backup name before
	// accepting mutations. File sync alone does not persist directory entries.
	if err := logFile.Sync(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("sync log on open: %w", err)
	}
	if err := db.fs.syncDir(directory); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

// Set stores key/value, overwriting any previous value. An error matching
// ErrNeedsRecovery requires Close and Open; the failed mutation may be recovered.
func (db *DB) Set(key, value []byte) error {
	if db == nil {
		return ErrClosed
	}
	return db.writeRecord(opSet, key, value)
}

// Get returns the stored value and true when the key exists.
func (db *DB) Get(key []byte) ([]byte, bool, error) {
	if db == nil {
		return nil, false, ErrClosed
	}
	db.mu.Lock()
	defer db.mu.Unlock()
	if err := db.stateError(); err != nil {
		return nil, false, err
	}
	if err := validateKey(key); err != nil {
		return nil, false, err
	}
	v, ok := db.index[string(key)]
	if !ok {
		return nil, false, nil
	}
	return append([]byte(nil), v...), true, nil
}

// Delete removes the key if present.
func (db *DB) Delete(key []byte) error {
	if db == nil {
		return ErrClosed
	}
	return db.writeRecord(opDelete, key, nil)
}

// Compact rewrites the log using a safe replacement protocol.
func (db *DB) Compact() error {
	if db == nil {
		return ErrClosed
	}
	db.mu.Lock()
	defer db.mu.Unlock()
	if err := db.stateError(); err != nil {
		return err
	}

	entries := make([]string, 0, len(db.index))
	for key := range db.index {
		entries = append(entries, key)
	}
	sort.Strings(entries)

	tempPath := db.logPath + ".tmp"
	tempFile, err := db.fs.openFile(tempPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("create compaction temp: %w", err)
	}
	defer db.fs.remove(tempPath)
	for _, key := range entries {
		value := db.index[key]
		record, err := encodeRecord(opSet, []byte(key), value)
		if err != nil {
			_ = tempFile.Close()
			return err
		}
		if n, err := tempFile.Write(record); err != nil {
			_ = tempFile.Close()
			return err
		} else if n != len(record) {
			_ = tempFile.Close()
			return io.ErrShortWrite
		}
	}
	if err := tempFile.Sync(); err != nil {
		_ = tempFile.Close()
		return fmt.Errorf("sync compaction temp: %w", err)
	}
	if err := tempFile.Close(); err != nil {
		return fmt.Errorf("close compaction temp: %w", err)
	}

	backupPath := db.logPath + ".bak"
	if err := db.fs.remove(backupPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove old backup: %w", err)
	}
	// From the first rename onward, any failure requires recovery. In
	// particular, db.log can still point at the backup after a failed swap.
	if err := db.fs.rename(db.logPath, backupPath); err != nil {
		return db.fail(fmt.Errorf("move active log to backup: %w", err))
	}
	if err := db.fs.syncDir(db.dir); err != nil {
		return db.fail(fmt.Errorf("sync directory after backup: %w", err))
	}
	if err := db.fs.rename(tempPath, db.logPath); err != nil {
		// Open restores the backup if the active name is absent.
		return db.fail(fmt.Errorf("replace active log: %w", err))
	}
	if err := db.fs.syncDir(db.dir); err != nil {
		return db.fail(fmt.Errorf("sync directory after compaction: %w", err))
	}

	if err := db.log.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
		return db.fail(fmt.Errorf("close active log: %w", err))
	}
	db.log = nil
	logFile, err := db.fs.openFile(db.logPath, os.O_RDWR|os.O_APPEND, 0o644)
	if err != nil {
		return db.fail(fmt.Errorf("reopen log after compaction: %w", err))
	}
	db.log = logFile

	if err := db.fs.remove(backupPath); err != nil && !os.IsNotExist(err) {
		return db.fail(fmt.Errorf("remove backup after compaction: %w", err))
	}
	if err := db.fs.syncDir(db.dir); err != nil {
		return db.fail(fmt.Errorf("sync directory after backup cleanup: %w", err))
	}
	return nil
}

// Close releases the database handles.
func (db *DB) Close() error {
	if db == nil {
		return nil
	}
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.closed {
		return nil
	}
	db.closed = true
	var errs []error
	if db.log != nil {
		if err := db.log.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
			errs = append(errs, fmt.Errorf("close log: %w", err))
		}
		db.log = nil
	}
	if db.lockFile != nil {
		if err := syscall.Flock(int(db.lockFile.Fd()), syscall.LOCK_UN); err != nil && !errors.Is(err, syscall.EBADF) {
			errs = append(errs, fmt.Errorf("release lock: %w", err))
		}
		if err := db.lockFile.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
			errs = append(errs, fmt.Errorf("close lock file: %w", err))
		}
		db.lockFile = nil
	}
	return errors.Join(errs...)
}

// stateError and fail are called while holding mu.
func (db *DB) stateError() error {
	if db.closed {
		return ErrClosed
	}
	if db.fault != nil {
		return db.fault
	}
	if db.log == nil {
		return ErrClosed
	}
	return nil
}

func (db *DB) fail(err error) error {
	db.fault = errors.Join(ErrNeedsRecovery, err)
	return db.fault
}

func (db *DB) writeRecord(op byte, key, value []byte) error {
	db.mu.Lock()
	defer db.mu.Unlock()
	if err := db.stateError(); err != nil {
		return err
	}

	record, err := encodeRecord(op, key, value)
	if err != nil {
		return err
	}
	if n, err := db.log.Write(record); err != nil {
		return db.fail(fmt.Errorf("append record: %w", err))
	} else if n != len(record) {
		return db.fail(io.ErrShortWrite)
	}
	if err := db.log.Sync(); err != nil {
		return db.fail(fmt.Errorf("sync record: %w", err))
	}

	switch op {
	case opSet:
		db.index[string(key)] = append([]byte(nil), value...)
	case opDelete:
		delete(db.index, string(key))
	}
	return nil
}

func encodeRecord(op byte, key, value []byte) ([]byte, error) {
	if op == opDelete && len(value) != 0 {
		return nil, fmt.Errorf("%w: delete record with value", ErrInvalidRecord)
	}
	if err := validateKeyValue(key, value); err != nil {
		return nil, err
	}
	if op != opSet && op != opDelete {
		return nil, fmt.Errorf("%w: unsupported operation %d", ErrInvalidRecord, op)
	}
	payloadLen := len(key) + len(value)
	if op == opDelete {
		payloadLen = len(key)
	}
	if payloadLen > maxEntryBytes {
		return nil, ErrEntryTooLarge
	}

	record := make([]byte, headerSize+payloadLen)
	copy(record[:4], magicBytes)
	record[4] = versionByte
	record[5] = op
	binary.LittleEndian.PutUint32(record[8:12], uint32(len(key)))
	binary.LittleEndian.PutUint32(record[12:16], uint32(len(value)))
	payload := record[headerSize:]
	copy(payload, key)
	if op == opSet {
		copy(payload[len(key):], value)
	}
	checksum := recordChecksum(record[:headerSize], payload)
	binary.LittleEndian.PutUint32(record[16:20], checksum)
	// Validate lengths before allocating or deciding that a payload is truncated.
	binary.LittleEndian.PutUint32(record[20:24], crc32.ChecksumIEEE(record[:20]))
	return record, nil
}

func recordChecksum(header, payload []byte) uint32 {
	if header[4] == legacyVersion {
		return crc32.ChecksumIEEE(payload)
	}
	return crc32.Update(crc32.ChecksumIEEE(header[:16]), crc32.IEEETable, payload)
}

// validateHeaderPrefix rejects corruption already visible in an incomplete
// header. Missing bytes alone are recoverable; impossible field values are not.
func validateHeaderPrefix(header []byte) error {
	prefix := min(len(header), len(magicBytes))
	if string(header[:prefix]) != magicBytes[:prefix] {
		return fmt.Errorf("%w: bad magic", ErrInvalidRecord)
	}
	if len(header) >= 5 && header[4] != versionByte && header[4] != legacyVersion {
		return fmt.Errorf("%w: unsupported version %d", ErrInvalidRecord, header[4])
	}
	if len(header) >= 6 && header[5] != opSet && header[5] != opDelete {
		return fmt.Errorf("%w: unsupported operation %d", ErrInvalidRecord, header[5])
	}
	for i := 6; i < min(len(header), 8); i++ {
		if header[i] != 0 {
			return fmt.Errorf("%w: nonzero reserved bytes", ErrInvalidRecord)
		}
	}
	if len(header) < 12 {
		return nil
	}
	keyLen := binary.LittleEndian.Uint32(header[8:12])
	if keyLen == 0 {
		return ErrInvalidKey
	}
	if keyLen > maxKeyBytes {
		return ErrKeyTooLarge
	}
	if len(header) < 16 {
		return nil
	}
	valueLen := binary.LittleEndian.Uint32(header[12:16])
	if valueLen > maxValueBytes {
		return ErrValueTooLarge
	}
	if uint64(keyLen)+uint64(valueLen) > maxEntryBytes {
		return ErrEntryTooLarge
	}
	if header[5] == opDelete && valueLen != 0 {
		return fmt.Errorf("%w: delete record with value", ErrInvalidRecord)
	}
	return nil
}

func parseHeader(header []byte) (byte, uint32, uint32, uint32, error) {
	if len(header) != legacyHeaderSize && len(header) != headerSize {
		return 0, 0, 0, 0, fmt.Errorf("%w: short header", ErrInvalidRecord)
	}
	if err := validateHeaderPrefix(header); err != nil {
		return 0, 0, 0, 0, err
	}
	if header[4] == versionByte {
		if len(header) != headerSize || crc32.ChecksumIEEE(header[:20]) != binary.LittleEndian.Uint32(header[20:24]) {
			return 0, 0, 0, 0, fmt.Errorf("%w: header checksum mismatch", ErrInvalidRecord)
		}
	} else if len(header) != legacyHeaderSize {
		return 0, 0, 0, 0, fmt.Errorf("%w: legacy header size", ErrInvalidRecord)
	}
	return header[5], binary.LittleEndian.Uint32(header[8:12]),
		binary.LittleEndian.Uint32(header[12:16]), binary.LittleEndian.Uint32(header[16:20]), nil
}

func (db *DB) rebuildIndex() error {
	file, err := os.Open(db.logPath)
	if err != nil {
		return fmt.Errorf("open log for recovery: %w", err)
	}
	defer file.Close()

	db.index = make(map[string][]byte)
	var validEnd int64
	for {
		var header [headerSize]byte
		n, readErr := io.ReadFull(file, header[:legacyHeaderSize])
		if err := validateHeaderPrefix(header[:n]); err != nil {
			return fmt.Errorf("%w at offset %d: %w", ErrInvalidRecord, validEnd, err)
		}
		if err := readErr; err != nil {
			if err == io.EOF {
				return nil
			}
			if err == io.ErrUnexpectedEOF {
				return db.truncateTail(validEnd)
			}
			return fmt.Errorf("read record header: %w", err)
		}
		recordHeaderSize := legacyHeaderSize
		if header[4] == versionByte {
			recordHeaderSize = headerSize
			if _, err := io.ReadFull(file, header[legacyHeaderSize:]); err != nil {
				if err == io.EOF || err == io.ErrUnexpectedEOF {
					return db.truncateTail(validEnd)
				}
				return fmt.Errorf("read header checksum: %w", err)
			}
		}

		op, keyLen, valueLen, checksum, err := parseHeader(header[:recordHeaderSize])
		if err != nil {
			return fmt.Errorf("%w at offset %d: %w", ErrInvalidRecord, validEnd, err)
		}
		payloadLen := int(keyLen) + int(valueLen)
		payload := make([]byte, payloadLen)
		if _, err := io.ReadFull(file, payload); err != nil {
			if err == io.EOF || err == io.ErrUnexpectedEOF {
				return db.truncateTail(validEnd)
			}
			return fmt.Errorf("read record payload: %w", err)
		}
		if recordChecksum(header[:], payload) != checksum {
			return fmt.Errorf("%w at offset %d: checksum mismatch", ErrInvalidRecord, validEnd)
		}

		key := payload[:keyLen]
		value := payload[keyLen:]
		switch op {
		case opSet:
			db.index[string(key)] = append([]byte(nil), value...)
		case opDelete:
			delete(db.index, string(key))
		}
		validEnd += int64(recordHeaderSize + payloadLen)
	}
}

func (db *DB) truncateTail(offset int64) error {
	if err := db.log.Truncate(offset); err != nil {
		return fmt.Errorf("truncate incomplete tail: %w", err)
	}
	if err := db.log.Sync(); err != nil {
		return fmt.Errorf("sync repaired log: %w", err)
	}
	return nil
}

func validateKey(key []byte) error {
	if len(key) == 0 {
		return ErrInvalidKey
	}
	if len(key) > maxKeyBytes {
		return ErrKeyTooLarge
	}
	return nil
}

func validateValue(value []byte) error {
	if len(value) > maxValueBytes {
		return ErrValueTooLarge
	}
	return nil
}

func validateKeyValue(key, value []byte) error {
	if err := validateKey(key); err != nil {
		return err
	}
	if err := validateValue(value); err != nil {
		return err
	}
	if len(key)+len(value) > maxEntryBytes {
		return ErrEntryTooLarge
	}
	return nil
}

func syncDir(dir string) error {
	dirFile, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("open directory: %w", err)
	}
	defer dirFile.Close()
	if err := dirFile.Sync(); err != nil {
		return fmt.Errorf("fsync directory: %w", err)
	}
	return nil
}

// Sync each newly created directory entry in its parent, including nested paths.
func makeDurableDir(dir string) error {
	dir = filepath.Clean(dir)
	info, err := os.Stat(dir)
	if err == nil {
		if !info.IsDir() {
			return fmt.Errorf("%s is not a directory", dir)
		}
		return nil
	}
	if !os.IsNotExist(err) {
		return err
	}
	parent := filepath.Dir(dir)
	if err := makeDurableDir(parent); err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0o755); err != nil && !os.IsExist(err) {
		return err
	}
	return syncDir(parent)
}
