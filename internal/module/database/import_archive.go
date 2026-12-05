package database

import (
	"archive/tar"
	"archive/zip"
	"compress/bzip2"
	"compress/gzip"
	"context"
	"github.com/klauspost/compress/zstd"
	"io"
	"strings"

	"ezpanel/internal/localize"
)

type zstdImportReadCloser struct {
	dec *zstd.Decoder
	err error
}

func newZstdImportReadCloser(r io.Reader) io.ReadCloser {
	dec, err := zstd.NewReader(r)
	return &zstdImportReadCloser{dec: dec, err: err}
}

func (z *zstdImportReadCloser) Read(p []byte) (int, error) {
	if z.err != nil {
		return 0, z.err
	}
	return z.dec.Read(p)
}

func (z *zstdImportReadCloser) Close() error {
	if z.dec != nil {
		z.dec.Close()
		z.dec = nil
	}
	return nil
}

var errImportTooLarge = localize.Error("error.file_exceeded_import_size_limit")

type importReader struct {
	ctx context.Context
	io.Reader
}

func (r importReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(p)
}

func copyImportFile(ctx context.Context, dst io.Writer, src io.Reader, limit int64) error {
	n, err := io.Copy(dst, io.LimitReader(importReader{ctx, src}, limit+1))
	if n > limit {
		return errImportTooLarge
	}
	if err == nil && n == 0 {
		return localize.Error("error.backup_file_is_empty")
	}
	return err
}

// 只读取归档中的 SQL 内容，归档条目路径不会写入文件系统。
func readImportSQL(ctx context.Context, dst io.Writer, src io.ReaderAt, size int64, name string, limit int64, entryLimit int) error {
	lower := strings.ToLower(name)
	if strings.HasSuffix(lower, ".zip") {
		archive, err := zip.NewReader(src, size)
		if err != nil {
			return err
		}
		archive.RegisterDecompressor(12, func(r io.Reader) io.ReadCloser {
			return io.NopCloser(bzip2.NewReader(r))
		})
		archive.RegisterDecompressor(93, newZstdImportReadCloser)
		if len(archive.File) > entryLimit {
			return localize.Error("error.archiving_entries_above_limit")
		}
		var sqlFile *zip.File
		for _, file := range archive.File {
			if !file.Mode().IsRegular() || !strings.HasSuffix(strings.ToLower(file.Name), ".sql") {
				continue
			}
			if sqlFile != nil {
				return localize.Error("error.the_compression_package_can_only_contain_one")
			}
			sqlFile = file
		}
		if sqlFile == nil {
			return localize.Error("error.there_is_no_importable_sql_file_in")
		}
		r, err := sqlFile.Open()
		if err != nil {
			return err
		}
		defer r.Close()
		return copyImportFile(ctx, dst, r, limit)
	}

	input := io.NewSectionReader(src, 0, size)
	if strings.HasSuffix(lower, ".sql") {
		return copyImportFile(ctx, dst, input, limit)
	}
	gz, err := gzip.NewReader(input)
	if err != nil {
		return err
	}
	defer gz.Close()
	if !strings.HasSuffix(lower, ".tar.gz") && !strings.HasSuffix(lower, ".tgz") {
		return copyImportFile(ctx, dst, gz, limit)
	}

	// TAR 的大小限制覆盖全部解压字节，包含跳过的条目和尾部。
	limited := &io.LimitedReader{R: importReader{ctx, gz}, N: limit + 1}
	archive := tar.NewReader(limited)
	found := false
	for entries := 0; ; entries++ {
		header, err := archive.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if entries >= entryLimit {
			return localize.Error("error.archiving_entries_above_limit")
		}
		if !header.FileInfo().Mode().IsRegular() || !strings.HasSuffix(strings.ToLower(header.Name), ".sql") {
			continue
		}
		if found {
			return localize.Error("error.the_compression_package_can_only_contain_one")
		}
		found = true
		if err := copyImportFile(ctx, dst, archive, limit); err != nil {
			return err
		}
	}
	if _, err := io.Copy(io.Discard, limited); err != nil {
		return err
	}
	if limited.N == 0 {
		return errImportTooLarge
	}
	if !found {
		return localize.Error("error.there_is_no_importable_sql_file_in")
	}
	return nil
}
