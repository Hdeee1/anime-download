package archiver

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const (
	FormatZip    = "zip"
	Format7z     = "7z"
	FormatTarZst = "tar.zst"
)

var videoExtensions = map[string]bool{
	".mp4":  true,
	".mkv":  true,
	".webm": true,
	".avi":  true,
}

// DefaultFormat returns "7z" when the 7z binary is available, otherwise "zip".
func DefaultFormat() string {
	if _, err := exec.LookPath("7z"); err == nil {
		return Format7z
	}
	return FormatZip
}

// AvailableFormats returns the list of archive formats usable on this host.
func AvailableFormats() []string {
	formats := []string{FormatZip}
	if _, err := exec.LookPath("7z"); err == nil {
		formats = append([]string{Format7z}, formats...)
	}
	if _, err := exec.LookPath("tar"); err == nil {
		if _, err := exec.LookPath("zstd"); err == nil {
			formats = append(formats, FormatTarZst)
		}
	}
	return formats
}

// NormalizeFormat validates and resolves an archive format string.
func NormalizeFormat(format string) (string, error) {
	f := strings.ToLower(strings.TrimSpace(format))
	if f == "" {
		return DefaultFormat(), nil
	}
	switch f {
	case FormatZip:
		return FormatZip, nil
	case Format7z:
		if _, err := exec.LookPath("7z"); err != nil {
			return "", fmt.Errorf("7z binary is not installed on this system")
		}
		return Format7z, nil
	case FormatTarZst:
		if _, err := exec.LookPath("tar"); err != nil {
			return "", fmt.Errorf("tar binary is not installed on this system")
		}
		if _, err := exec.LookPath("zstd"); err != nil {
			return "", fmt.Errorf("zstd binary is not installed on this system")
		}
		return FormatTarZst, nil
	default:
		return "", fmt.Errorf("unsupported archive format %q (supported: 7z, zip, tar.zst)", format)
	}
}

// ArchiveFile compresses videoPath into the requested archive format in the same directory
// and removes the original video file only after verifying the archive is non-empty.
func ArchiveFile(ctx context.Context, videoPath, format string) (archivePath string, archiveSize int64, oldSize int64, err error) {
	normFormat, err := NormalizeFormat(format)
	if err != nil {
		return "", 0, 0, err
	}

	info, err := os.Stat(videoPath)
	if err != nil {
		return "", 0, 0, fmt.Errorf("stat source video %q: %w", videoPath, err)
	}
	if info.IsDir() || info.Size() == 0 {
		return "", 0, 0, fmt.Errorf("source video %q is invalid or empty", videoPath)
	}
	oldSize = info.Size()

	dir := filepath.Dir(videoPath)
	videoBase := filepath.Base(videoPath)
	stem := strings.TrimSuffix(videoBase, filepath.Ext(videoBase))
	archivePath = filepath.Join(dir, stem+"."+normFormat)
	tmpArchivePath := archivePath + ".tmp"

	// Ensure clean temporary target
	_ = os.Remove(tmpArchivePath)

	switch normFormat {
	case FormatZip:
		err = createZipArchive(ctx, videoPath, tmpArchivePath)
	case Format7z:
		err = create7zArchive(ctx, dir, videoBase, tmpArchivePath)
	case FormatTarZst:
		err = createTarZstArchive(ctx, dir, videoBase, tmpArchivePath)
	}
	if err != nil {
		_ = os.Remove(tmpArchivePath)
		return "", 0, oldSize, err
	}

	arcInfo, err := os.Stat(tmpArchivePath)
	if err != nil || arcInfo.Size() == 0 {
		_ = os.Remove(tmpArchivePath)
		return "", 0, oldSize, fmt.Errorf("created archive is missing or empty")
	}
	archiveSize = arcInfo.Size()

	if err := os.Rename(tmpArchivePath, archivePath); err != nil {
		_ = os.Remove(tmpArchivePath)
		return "", 0, oldSize, fmt.Errorf("finalize archive %q: %w", archivePath, err)
	}

	if err := os.Remove(videoPath); err != nil {
		return archivePath, archiveSize, oldSize, fmt.Errorf("archive created, but failed to remove original video %q: %w", videoPath, err)
	}

	return archivePath, archiveSize, oldSize, nil
}

// ExtractArchive extracts an archive (.zip, .7z, .tar.zst) into its directory,
// normalizes the extracted video filename to <baseName><ext>, and removes the archive on success.
func ExtractArchive(ctx context.Context, archivePath, baseName string) (videoPath string, videoSize int64, oldSize int64, err error) {
	info, err := os.Stat(archivePath)
	if err != nil {
		return "", 0, 0, fmt.Errorf("stat archive %q: %w", archivePath, err)
	}
	if info.IsDir() || info.Size() == 0 {
		return "", 0, 0, fmt.Errorf("archive %q is invalid or empty", archivePath)
	}
	oldSize = info.Size()

	dir := filepath.Dir(archivePath)
	tmpDir, err := os.MkdirTemp(dir, ".extract-*")
	if err != nil {
		return "", 0, oldSize, fmt.Errorf("create temp extract dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	lower := strings.ToLower(archivePath)
	switch {
	case strings.HasSuffix(lower, ".zip"):
		err = extractZip(ctx, archivePath, tmpDir)
	case strings.HasSuffix(lower, ".7z"):
		if _, lookErr := exec.LookPath("7z"); lookErr != nil {
			return "", 0, oldSize, fmt.Errorf("7z binary is required to extract %s", filepath.Base(archivePath))
		}
		err = runCommand(ctx, dir, "7z", "x", "-y", "-o"+tmpDir, archivePath)
	case strings.HasSuffix(lower, ".tar.zst"):
		if _, lookErr := exec.LookPath("tar"); lookErr != nil {
			return "", 0, oldSize, fmt.Errorf("tar binary is required to extract %s", filepath.Base(archivePath))
		}
		if _, lookErr := exec.LookPath("zstd"); lookErr != nil {
			return "", 0, oldSize, fmt.Errorf("zstd binary is required to extract %s", filepath.Base(archivePath))
		}
		err = runCommand(ctx, dir, "tar", "-I", "zstd", "-xf", archivePath, "-C", tmpDir)
	default:
		return "", 0, oldSize, fmt.Errorf("unsupported archive file %q", filepath.Base(archivePath))
	}
	if err != nil {
		return "", 0, oldSize, err
	}

	// Find largest extracted video file
	var bestVideo string
	var bestSize int64
	walkErr := filepath.WalkDir(tmpDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(d.Name()))
		if !videoExtensions[ext] {
			return nil
		}
		fi, statErr := d.Info()
		if statErr != nil {
			return nil
		}
		if fi.Size() > bestSize {
			bestSize = fi.Size()
			bestVideo = path
		}
		return nil
	})
	if walkErr != nil {
		return "", 0, oldSize, fmt.Errorf("scan extracted files: %w", walkErr)
	}
	if bestVideo == "" || bestSize == 0 {
		return "", 0, oldSize, fmt.Errorf("no valid video file (.mp4/.mkv/.webm/.avi) found inside archive")
	}

	targetExt := strings.ToLower(filepath.Ext(bestVideo))
	videoPath = filepath.Join(dir, baseName+targetExt)
	tmpTarget := videoPath + ".extract.tmp"
	_ = os.Remove(tmpTarget)

	if err := os.Rename(bestVideo, tmpTarget); err != nil {
		if copyErr := copyFile(bestVideo, tmpTarget); copyErr != nil {
			_ = os.Remove(tmpTarget)
			return "", 0, oldSize, fmt.Errorf("move extracted video: %w", copyErr)
		}
	}

	if err := os.Rename(tmpTarget, videoPath); err != nil {
		_ = os.Remove(tmpTarget)
		return "", 0, oldSize, fmt.Errorf("finalize extracted video: %w", err)
	}

	if err := os.Remove(archivePath); err != nil {
		return videoPath, bestSize, oldSize, fmt.Errorf("video extracted, but failed to remove archive %q: %w", archivePath, err)
	}

	return videoPath, bestSize, oldSize, nil
}

func createZipArchive(ctx context.Context, srcPath, dstZipPath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	src, err := os.Open(srcPath)
	if err != nil {
		return fmt.Errorf("open source video: %w", err)
	}
	defer src.Close()

	dst, err := os.Create(dstZipPath)
	if err != nil {
		return fmt.Errorf("create zip file: %w", err)
	}

	zw := zip.NewWriter(dst)
	header := &zip.FileHeader{
		Name:   filepath.Base(srcPath),
		Method: zip.Deflate,
	}
	w, err := zw.CreateHeader(header)
	if err != nil {
		_ = zw.Close()
		_ = dst.Close()
		return fmt.Errorf("create zip entry: %w", err)
	}

	if _, err := copyWithContext(ctx, w, src); err != nil {
		_ = zw.Close()
		_ = dst.Close()
		return fmt.Errorf("write zip entry: %w", err)
	}

	if err := zw.Close(); err != nil {
		_ = dst.Close()
		return fmt.Errorf("close zip writer: %w", err)
	}
	if err := dst.Close(); err != nil {
		return fmt.Errorf("close zip file: %w", err)
	}
	return nil
}

func create7zArchive(ctx context.Context, dir, videoBase, tmpArchivePath string) error {
	return runCommand(ctx, dir, "7z", "a", "-t7z", "-y", "-mx=5", tmpArchivePath, videoBase)
}

func createTarZstArchive(ctx context.Context, dir, videoBase, tmpArchivePath string) error {
	return runCommand(ctx, dir, "tar", "-I", "zstd", "-cf", tmpArchivePath, "-C", dir, videoBase)
}

func extractZip(ctx context.Context, archivePath, destDir string) error {
	r, err := zip.OpenReader(archivePath)
	if err != nil {
		return fmt.Errorf("open zip archive: %w", err)
	}
	defer r.Close()

	cleanDest := filepath.Clean(destDir)
	for _, f := range r.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		if f.Mode()&os.ModeSymlink != 0 {
			continue
		}

		targetPath := filepath.Join(cleanDest, f.Name)
		rel, err := filepath.Rel(cleanDest, targetPath)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(f.Name) {
			return fmt.Errorf("unsafe path in zip archive: %q", f.Name)
		}

		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(targetPath, 0755); err != nil {
				return fmt.Errorf("create dir %q: %w", targetPath, err)
			}
			continue
		}

		if err := os.MkdirAll(filepath.Dir(targetPath), 0755); err != nil {
			return fmt.Errorf("create parent dir: %w", err)
		}

		rc, err := f.Open()
		if err != nil {
			return fmt.Errorf("open zip entry %q: %w", f.Name, err)
		}

		out, err := os.OpenFile(targetPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
		if err != nil {
			_ = rc.Close()
			return fmt.Errorf("create extracted file %q: %w", targetPath, err)
		}

		_, copyErr := copyWithContext(ctx, out, rc)
		closeOutErr := out.Close()
		_ = rc.Close()
		if copyErr != nil {
			return fmt.Errorf("extract zip entry %q: %w", f.Name, copyErr)
		}
		if closeOutErr != nil {
			return fmt.Errorf("close extracted file %q: %w", targetPath, closeOutErr)
		}
	}
	return nil
}

func runCommand(ctx context.Context, dir, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	output, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(output))
		if msg == "" {
			return fmt.Errorf("%s failed: %w", name, err)
		}
		return fmt.Errorf("%s failed: %w (%s)", name, err, msg)
	}
	return nil
}

func copyWithContext(ctx context.Context, dst io.Writer, src io.Reader) (int64, error) {
	buf := make([]byte, 64*1024)
	var written int64
	for {
		if err := ctx.Err(); err != nil {
			return written, err
		}
		n, rErr := src.Read(buf)
		if n > 0 {
			w, wErr := dst.Write(buf[:n])
			written += int64(w)
			if wErr != nil {
				return written, wErr
			}
			if w != n {
				return written, io.ErrShortWrite
			}
		}
		if rErr != nil {
			if rErr == io.EOF {
				return written, nil
			}
			return written, rErr
		}
	}
}

func copyFile(srcPath, dstPath string) error {
	src, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer src.Close()

	dst, err := os.Create(dstPath)
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()
		return err
	}
	return dst.Close()
}
