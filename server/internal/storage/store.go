// Package storage 提供技能文件与 bundle 的对象存储边界。
package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ErrObjectNotFound 表示对象存储中不存在目标 key。
var ErrObjectNotFound = errors.New("对象不存在")

// ObjectInfo 描述一个已保存对象的基础元数据。
type ObjectInfo struct {
	Key  string
	Size int64
}

// Store 定义技能文件和 bundle 的最小对象存储能力。
type Store interface {
	// Put 原子保存对象内容并返回最终元数据。
	Put(ctx context.Context, key string, reader io.Reader) (ObjectInfo, error)
	// Open 打开已保存对象，调用方负责关闭返回的内容流。
	Open(ctx context.Context, key string) (io.ReadCloser, ObjectInfo, error)
	// Delete 删除对象；目标不存在时保持幂等成功。
	Delete(ctx context.Context, key string) error
}

// LocalStore 使用本地文件系统实现对象存储。
type LocalStore struct {
	root string
}

// NewLocalStore 创建本地对象存储并确保根目录存在。
func NewLocalStore(root string) (*LocalStore, error) {
	absoluteRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("解析存储根目录: %w", err)
	}
	if err := os.MkdirAll(absoluteRoot, 0o750); err != nil {
		return nil, fmt.Errorf("创建存储根目录: %w", err)
	}
	return &LocalStore{root: absoluteRoot}, nil
}

// Put 原子保存对象内容并返回最终元数据。
func (s *LocalStore) Put(ctx context.Context, key string, reader io.Reader) (ObjectInfo, error) {
	if err := ctx.Err(); err != nil {
		return ObjectInfo{}, err
	}
	target, err := s.resolve(key)
	if err != nil {
		return ObjectInfo{}, err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
		return ObjectInfo{}, fmt.Errorf("创建对象目录: %w", err)
	}

	temporary, err := os.CreateTemp(filepath.Dir(target), ".skillhub-object-*")
	if err != nil {
		return ObjectInfo{}, fmt.Errorf("创建临时对象: %w", err)
	}
	temporaryName := temporary.Name()
	defer func() { _ = os.Remove(temporaryName) }()

	size, copyErr := io.Copy(temporary, reader)
	closeErr := temporary.Close()
	if copyErr != nil {
		return ObjectInfo{}, fmt.Errorf("写入对象: %w", copyErr)
	}
	if closeErr != nil {
		return ObjectInfo{}, fmt.Errorf("关闭临时对象: %w", closeErr)
	}
	if err := os.Chmod(temporaryName, 0o640); err != nil {
		return ObjectInfo{}, fmt.Errorf("设置对象权限: %w", err)
	}
	if err := os.Rename(temporaryName, target); err != nil {
		return ObjectInfo{}, fmt.Errorf("提交对象: %w", err)
	}
	return ObjectInfo{Key: key, Size: size}, nil
}

// Open 打开已保存对象，调用方负责关闭返回的内容流。
func (s *LocalStore) Open(ctx context.Context, key string) (io.ReadCloser, ObjectInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, ObjectInfo{}, err
	}
	target, err := s.resolve(key)
	if err != nil {
		return nil, ObjectInfo{}, err
	}
	file, err := os.Open(target)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ObjectInfo{}, ErrObjectNotFound
	}
	if err != nil {
		return nil, ObjectInfo{}, fmt.Errorf("打开对象: %w", err)
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, ObjectInfo{}, fmt.Errorf("读取对象元数据: %w", err)
	}
	return file, ObjectInfo{Key: key, Size: info.Size()}, nil
}

// Delete 删除对象；目标不存在时保持幂等成功。
func (s *LocalStore) Delete(ctx context.Context, key string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	target, err := s.resolve(key)
	if err != nil {
		return err
	}
	if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("删除对象: %w", err)
	}
	return nil
}

func (s *LocalStore) resolve(key string) (string, error) {
	// TIPS: object key 是跨存储实现的逻辑路径，统一拒绝绝对路径、反斜线和父目录跳转。
	if key == "" || filepath.IsAbs(key) || strings.Contains(key, "\\") {
		return "", fmt.Errorf("非法对象 key: %q", key)
	}
	cleanKey := filepath.Clean(key)
	if cleanKey == "." || cleanKey == ".." || strings.HasPrefix(cleanKey, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("非法对象 key: %q", key)
	}
	target := filepath.Join(s.root, cleanKey)
	relative, err := filepath.Rel(s.root, target)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("对象 key 超出存储根目录: %q", key)
	}
	return target, nil
}
