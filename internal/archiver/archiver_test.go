package archiver

import (
	"archive/zip"
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestArchiveAndExtractZip_RoundTrip(t *testing.T) {
	dir := t.TempDir()
	baseName := "Test Anime - S01E01"
	videoPath := filepath.Join(dir, baseName+".mp4")
	payload := bytes.Repeat([]byte("fake-video-stream-data-0123456789"), 2048)

	if err := os.WriteFile(videoPath, payload, 0644); err != nil {
		t.Fatalf("write video: %v", err)
	}

	arcPath, arcSize, oldSize, err := ArchiveFile(context.Background(), videoPath, FormatZip)
	if err != nil {
		t.Fatalf("ArchiveFile(zip) failed: %v", err)
	}
	if oldSize != int64(len(payload)) {
		t.Fatalf("expected oldSize=%d, got %d", len(payload), oldSize)
	}
	if arcSize <= 0 {
		t.Fatalf("expected positive archive size, got %d", arcSize)
	}
	if filepath.Base(arcPath) != baseName+".zip" {
		t.Fatalf("unexpected archive path: %s", arcPath)
	}
	if _, err := os.Stat(videoPath); !os.IsNotExist(err) {
		t.Fatalf("expected original video to be removed after archive")
	}

	extractedPath, extractedSize, arcOldSize, err := ExtractArchive(context.Background(), arcPath, baseName)
	if err != nil {
		t.Fatalf("ExtractArchive(zip) failed: %v", err)
	}
	if arcOldSize != arcSize {
		t.Fatalf("expected oldSize=%d, got %d", arcSize, arcOldSize)
	}
	if extractedPath != videoPath {
		t.Fatalf("expected extracted path %s, got %s", videoPath, extractedPath)
	}
	if extractedSize != int64(len(payload)) {
		t.Fatalf("expected extractedSize=%d, got %d", len(payload), extractedSize)
	}
	if _, err := os.Stat(arcPath); !os.IsNotExist(err) {
		t.Fatalf("expected archive to be removed after extract")
	}

	got, err := os.ReadFile(extractedPath)
	if err != nil {
		t.Fatalf("read extracted video: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("extracted payload mismatch")
	}
}

func TestArchiveAndExtract7z_RoundTripIfAvailable(t *testing.T) {
	if _, err := exec.LookPath("7z"); err != nil {
		t.Skip("7z binary not installed")
	}
	dir := t.TempDir()
	baseName := "Test Anime - S01E02"
	videoPath := filepath.Join(dir, baseName+".mp4")
	payload := bytes.Repeat([]byte("7z-video-stream-data-abcdef"), 2048)

	if err := os.WriteFile(videoPath, payload, 0644); err != nil {
		t.Fatalf("write video: %v", err)
	}

	arcPath, _, _, err := ArchiveFile(context.Background(), videoPath, Format7z)
	if err != nil {
		t.Fatalf("ArchiveFile(7z) failed: %v", err)
	}
	if filepath.Base(arcPath) != baseName+".7z" {
		t.Fatalf("unexpected 7z path: %s", arcPath)
	}

	extractedPath, _, _, err := ExtractArchive(context.Background(), arcPath, baseName)
	if err != nil {
		t.Fatalf("ExtractArchive(7z) failed: %v", err)
	}
	got, err := os.ReadFile(extractedPath)
	if err != nil {
		t.Fatalf("read extracted video: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("extracted 7z payload mismatch")
	}
}

func TestExtractArchive_RejectsZipSlip(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "evil.zip")

	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatalf("create zip: %v", err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("../../evil.mp4")
	if err != nil {
		t.Fatalf("create entry: %v", err)
	}
	_, _ = w.Write([]byte("malicious"))
	_ = zw.Close()
	_ = f.Close()

	_, _, _, err = ExtractArchive(context.Background(), zipPath, "Test Anime - S01E01")
	if err == nil || !strings.Contains(err.Error(), "unsafe path") {
		t.Fatalf("expected unsafe path error, got: %v", err)
	}
}

func TestExtractArchive_NormalizesExternalArchiveFilename(t *testing.T) {
	dir := t.TempDir()
	baseName := "My Anime - S01E03"
	zipPath := filepath.Join(dir, baseName+".mp4.zip")

	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatalf("create zip: %v", err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("nested/original-fansub-name-1080p.mkv")
	if err != nil {
		t.Fatalf("create entry: %v", err)
	}
	payload := []byte("mkv-video-bytes")
	_, _ = w.Write(payload)
	_ = zw.Close()
	_ = f.Close()

	videoPath, size, _, err := ExtractArchive(context.Background(), zipPath, baseName)
	if err != nil {
		t.Fatalf("ExtractArchive failed: %v", err)
	}
	expectedPath := filepath.Join(dir, baseName+".mkv")
	if videoPath != expectedPath {
		t.Fatalf("expected %s, got %s", expectedPath, videoPath)
	}
	if size != int64(len(payload)) {
		t.Fatalf("expected size %d, got %d", len(payload), size)
	}
}

func TestArchiveFile_ErrorsOnMissingOrEmpty(t *testing.T) {
	dir := t.TempDir()
	if _, _, _, err := ArchiveFile(context.Background(), filepath.Join(dir, "missing.mp4"), FormatZip); err == nil {
		t.Fatalf("expected error for missing file")
	}

	emptyPath := filepath.Join(dir, "empty.mp4")
	if err := os.WriteFile(emptyPath, nil, 0644); err != nil {
		t.Fatalf("write empty: %v", err)
	}
	if _, _, _, err := ArchiveFile(context.Background(), emptyPath, FormatZip); err == nil {
		t.Fatalf("expected error for empty file")
	}
}
