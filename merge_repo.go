package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
)

type mergeStage struct {
	mode string
	oid  string
}

type mergeStages [3]mergeStage

type mergeEntry struct {
	path   string
	reason string
	file   *mergeFile
}

type mergeRepo struct {
	dir  string
	root *os.Root
	repo *git.Repository
}

type mergeSnapshot struct {
	text string
	info os.FileInfo
}

type mergeFile struct {
	path     string
	stages   mergeStages
	disk     mergeSnapshot
	base     string // the merge base, empty when the sides share none
	current  string
	incoming string
	width    int
	pending  bool
}

func openMergeRepo(ctx context.Context, dir string) (*mergeRepo, error) {
	output, err := gitOutput(ctx, dir, false, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, fmt.Errorf("open Git worktree: %w", err)
	}
	dir = strings.TrimSuffix(string(output), "\n")
	repo, err := git.PlainOpenWithOptions(dir, &git.PlainOpenOptions{EnableDotGitCommonDir: true})
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	return &mergeRepo{dir: dir, root: root, repo: repo}, nil
}

func (repo *mergeRepo) relativePath(dir, input string) (string, error) {
	if input == "" {
		return "", errors.New("expected a file path")
	}
	path := input
	if !filepath.IsAbs(path) {
		// Reconcile the caller's directory with Git's canonical worktree root.
		resolved, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return "", err
		}
		path = filepath.Join(resolved, path)
	}
	path, err := filepath.Rel(repo.dir, path)
	if err != nil || !validMergePath(path) {
		return "", fmt.Errorf("%q is outside the worktree or is not a file path", input)
	}
	return filepath.ToSlash(path), nil
}

func validMergePath(path string) bool {
	if path == "." || !filepath.IsLocal(path) || filepath.Clean(path) != path {
		return false
	}
	for component := range strings.SplitSeq(path, string(filepath.Separator)) {
		if strings.EqualFold(component, ".git") {
			return false
		}
	}
	return true
}

func (repo *mergeRepo) stages(ctx context.Context, path ...string) (map[string]mergeStages, error) {
	args := append([]string{"--literal-pathspecs", "ls-files", "--unmerged", "-z", "--"}, path...)
	output, err := gitOutput(ctx, repo.dir, false, args...)
	if err != nil {
		return nil, err
	}
	files := make(map[string]mergeStages)
	for output := range bytes.SplitSeq(output, []byte{0}) {
		if len(output) == 0 {
			continue
		}
		header, name, ok := bytes.Cut(output, []byte{'\t'})
		fields := bytes.Fields(header)
		if !ok || len(fields) != 3 || len(fields[2]) != 1 || fields[2][0] < '1' || fields[2][0] > '3' || len(name) == 0 {
			return nil, errors.New("invalid Git unmerged index entry")
		}
		key := string(name)
		entry := files[key]
		entry[fields[2][0]-'1'] = mergeStage{mode: string(fields[0]), oid: string(fields[1])}
		files[key] = entry
	}
	return files, nil
}

func (repo *mergeRepo) entries(ctx context.Context) ([]mergeEntry, error) {
	stages, err := repo.stages(ctx)
	if err != nil {
		return nil, err
	}
	files := make([]mergeEntry, 0, len(stages))
	for path, stages := range stages {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		entry := mergeEntry{path: path}
		file, err := repo.load(ctx, path, stages)
		if err != nil {
			entry.reason = err.Error()
		} else {
			entry.file = file
		}
		files = append(files, entry)
	}
	slices.SortFunc(files, func(a, b mergeEntry) int { return strings.Compare(a.path, b.path) })
	return files, nil
}

func (repo *mergeRepo) load(ctx context.Context, path string, stages mergeStages) (*mergeFile, error) {
	for _, stage := range stages {
		switch stage.mode {
		case "", "100644", "100755":
		case "120000":
			return nil, errors.New("symlink conflict")
		case "160000":
			return nil, errors.New("submodule conflict")
		default:
			return nil, errors.New("non-regular file conflict")
		}
	}
	if stages[1].oid == "" || stages[2].oid == "" {
		if stages == (mergeStages{}) {
			return nil, errors.New("file is not unmerged")
		}
		return nil, errors.New("modify/delete or other conflict missing one side")
	}

	attrs, err := gitOutput(ctx, repo.dir, false, "check-attr", "-z", "merge", "conflict-marker-size", "--", path)
	if err != nil {
		return nil, err
	}
	fields := strings.Split(string(attrs), "\x00")
	if len(fields) != 7 {
		return nil, errors.New("invalid Git conflict attributes")
	}
	if fields[2] == "unset" || fields[2] == "binary" {
		return nil, errors.New("binary merge driver")
	}
	width := 7
	if size, err := strconv.Atoi(fields[5]); err == nil && size > 0 {
		width = size
	}
	disk, err := repo.snapshot(path)
	if err != nil {
		return nil, err
	}
	if !mergeText(disk.text) {
		return nil, errors.New("working file is binary or is not UTF-8")
	}
	var sources [3]string
	for i, stage := range stages {
		if stage.oid == "" {
			continue
		}
		hash := plumbing.NewHash(stage.oid)
		if hash.String() != stage.oid {
			return nil, errors.New("unsupported Git object ID")
		}
		blob, err := repo.repo.BlobObject(hash)
		if err != nil {
			return nil, fmt.Errorf("read index stage %d: %w", i+1, err)
		}
		reader, err := blob.Reader()
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(reader)
		reader.Close()
		if err != nil {
			return nil, err
		}
		sources[i] = string(data)
		if !mergeText(sources[i]) {
			return nil, errors.New("binary or non-UTF-8 conflict")
		}
	}
	return &mergeFile{path: path, stages: stages, disk: disk, base: sources[0], current: sources[1], incoming: sources[2], width: width}, nil
}

func mergeText(text string) bool {
	return utf8.ValidString(text) && !strings.ContainsRune(text, 0)
}

func (repo *mergeRepo) snapshot(path string) (mergeSnapshot, error) {
	path = filepath.FromSlash(path)
	if !validMergePath(path) {
		return mergeSnapshot{}, errors.New("invalid worktree path")
	}
	var prefix string
	var expected os.FileInfo
	for component := range strings.SplitSeq(path, string(filepath.Separator)) {
		prefix = filepath.Join(prefix, component)
		info, err := repo.root.Lstat(prefix)
		if err != nil {
			return mergeSnapshot{}, err
		}
		if prefix != path {
			if !info.IsDir() {
				return mergeSnapshot{}, errors.New("worktree path crosses a symbolic link or non-directory")
			}
			continue
		}
		if !info.Mode().IsRegular() {
			return mergeSnapshot{}, errors.New("working file is not a regular file")
		}
		expected = info
	}
	file, err := repo.root.Open(path)
	if err != nil {
		return mergeSnapshot{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return mergeSnapshot{}, err
	}
	if !info.Mode().IsRegular() || !os.SameFile(expected, info) {
		return mergeSnapshot{}, errors.New("working file changed while opening it")
	}
	text, err := io.ReadAll(file)
	if err != nil {
		return mergeSnapshot{}, err
	}
	after, err := file.Stat()
	if err != nil {
		return mergeSnapshot{}, err
	}
	if info.Size() != after.Size() || !info.ModTime().Equal(after.ModTime()) || info.Mode() != after.Mode() {
		return mergeSnapshot{}, errors.New("working file changed while reading it")
	}
	return mergeSnapshot{text: string(text), info: after}, nil
}

func (repo *mergeRepo) verify(ctx context.Context, file *mergeFile) error {
	stages, err := repo.stages(ctx, file.path)
	if err != nil {
		return err
	}
	if stages[file.path] != file.stages {
		return errors.New("Git index stages changed externally")
	}
	disk, err := repo.snapshot(file.path)
	if err != nil {
		return err
	}
	if !os.SameFile(disk.info, file.disk.info) || disk.info.Mode() != file.disk.info.Mode() || disk.text != file.disk.text {
		return errors.New("working file changed externally")
	}
	return nil
}

func (repo *mergeRepo) complete(ctx context.Context, file *mergeFile, result string) error {
	blocks, err := scanConflicts(result, file.width)
	if err != nil || len(blocks) != 0 || !mergeText(result) {
		return errors.New("resolve all conflict markers before completing the merge")
	}
	if err := repo.verify(ctx, file); err != nil {
		return err
	}
	if result != file.disk.text {
		if err := repo.replace(ctx, file, result); err != nil {
			return err
		}
	}
	file.pending = true
	if err := repo.verify(ctx, file); err != nil {
		return fmt.Errorf("result saved, staging blocked: %w", err)
	}
	// update-index stages the exact file and rejects a directory at this path.
	if _, err := gitOutput(ctx, repo.dir, false, "update-index", "--add", "--", file.path); err != nil {
		return fmt.Errorf("result saved, staging failed (Ctrl+S retries): %w", err)
	}
	file.pending = false
	return nil
}

func (repo *mergeRepo) replace(ctx context.Context, file *mergeFile, result string) error {
	path := filepath.FromSlash(file.path)
	parent, err := repo.root.OpenRoot(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer parent.Close()
	mode := file.disk.info.Mode() & (os.ModePerm | os.ModeSetuid | os.ModeSetgid | os.ModeSticky)
	info, err := writeFileAtomic(parent, filepath.Base(path), result, mode, func() error {
		return repo.verify(ctx, file)
	})
	if err != nil {
		return err
	}
	file.disk = mergeSnapshot{text: result, info: info}
	return nil
}

// writeFileAtomic replaces name in parent with content through a synced temporary file.
// verify runs after the content is on disk and before the rename, and can veto it.
func writeFileAtomic(parent *os.Root, name, content string, mode os.FileMode, verify func() error) (os.FileInfo, error) {
	var nonce [12]byte
	rand.Read(nonce[:])
	temporary := ".rift-" + hex.EncodeToString(nonce[:])
	temp, err := parent.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	defer parent.Remove(temporary)
	defer temp.Close()
	if _, err := io.WriteString(temp, content); err != nil {
		return nil, err
	}
	if err := temp.Chmod(mode); err != nil {
		return nil, err
	}
	if err := temp.Sync(); err != nil {
		return nil, err
	}
	info, err := temp.Stat()
	if err != nil {
		return nil, err
	}
	if err := temp.Close(); err != nil {
		return nil, err
	}
	if verify != nil {
		if err := verify(); err != nil {
			return nil, err
		}
	}
	if err := parent.Rename(temporary, name); err != nil {
		return nil, err
	}
	return info, nil
}
