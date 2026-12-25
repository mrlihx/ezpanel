package file

import (
	"errors"
	"ezpanel/internal/auth"
	"ezpanel/internal/localize"
	"ezpanel/internal/pathsafe"
	"ezpanel/internal/response"
	"ezpanel/internal/task"
	"github.com/gin-gonic/gin"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

func (m *Module) upload(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2<<30)
	reader, e := c.Request.MultipartReader()
	if e != nil {
		response.FailEvent(c, response.Invalid, "api.upload_format_invalid")
		return
	}
	dir := ""
	overwrite := false
	count := 0
	uploaded := []string{}
	locale := localize.FromRequest(c.Request)
	result := task.BatchResult{Results: []task.ItemResult{}}
	for {
		part, e := reader.NextPart()
		if e == io.EOF {
			break
		}
		if e != nil {
			var max *http.MaxBytesError
			if errors.As(e, &max) {
				fail(c, errLimit)
			} else {
				response.FailEvent(c, response.Invalid, "api.upload_aborted_or_format_invalid")
			}
			return
		}
		field := part.FormName()
		if field == "dir" || field == "overwrite" {
			if count > 0 {
				response.FailEvent(c, response.Invalid, "api.upload_parameters_must_be_in_front_of")
				return
			}
			b, e := io.ReadAll(io.LimitReader(part, 8193))
			part.Close()
			if e != nil || len(b) > 8192 {
				response.FailEvent(c, response.Invalid, "api.invalid_upload_parameter")
				return
			}
			if field == "dir" {
				c.Set("panel.auditName", string(b))
				if !auth.Current(c).IsAdminSession() && isNonAdminRestrictedPath(string(b)) {
					fail(c, pathsafe.ErrProtected)
					return
				}
				dir, e = m.policy.Check(string(b), true)
				if e != nil {
					fail(c, e)
					return
				}
				if !auth.Current(c).IsAdminSession() && isNonAdminRestrictedPath(dir) {
					fail(c, pathsafe.ErrProtected)
					return
				}
				c.Set("panel.auditName", dir)
			} else {
				if string(b) != "true" && string(b) != "false" {
					response.FailEvent(c, response.Invalid, "api.overwrite_parameters_invalid")
					return
				}
				overwrite = string(b) == "true"
			}
			continue
		}
		if (field != "files[]" && field != "dirs[]") || dir == "" {
			response.FailEvent(c, response.Invalid, "api.please_provide_upload_directories_and_files_first")
			return
		}
		count++
		if count > 100 {
			fail(c, errLimit)
			return
		}
		_, params, e := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
		name := params["filename"]
		isDir := field == "dirs[]"
		if isDir {
			var value []byte
			value, e = io.ReadAll(io.LimitReader(part, 8193))
			part.Close()
			name = string(value)
		}
		parts := uploadPathParts(name)
		if e != nil || parts == nil {
			response.FailEvent(c, response.Invalid, "api.file_is_invalid_relative_path")
			return
		}
		dst, e := m.policy.CheckLink(filepath.Join(dir, name), true)
		if e == nil && !auth.Current(c).IsAdminSession() && isNonAdminRestrictedPath(dst) {
			e = pathsafe.ErrProtected
		}
		if e != nil {
			c.Set("panel.auditName", filepath.Join(dir, name))
			fail(c, e)
			return
		}
		c.Set("panel.auditName", dst)
		dirs := parts[:len(parts)-1]
		if isDir {
			dirs = parts
		}
		e = makeUploadDirectories(dir, dirs)
		if e == nil && !isDir {
			e = m.atomic(c.Request.Context(), dst, part, overwrite, 2<<30, 0755)
		}
		part.Close()
		code, event := errorResult(e)
		result.Results = append(result.Results, task.ItemResult{Target: name, Code: code, Msg: locale.Render(event)})
		if e != nil {
			result.FailedCount++
			var max *http.MaxBytesError
			if errors.As(e, &max) || strings.Contains(e.Error(), "request body too large") {
				fail(c, errLimit)
				return
			}
		} else {
			result.SuccessCount++
			uploaded = append(uploaded, dst)
		}
	}
	if count == 0 {
		response.FailEvent(c, response.Invalid, "api.select_file_uploading")
		return
	}
	if len(uploaded) > 0 {
		setAudit(c, "upload", "audit.file.uploaded_file", summarizePaths(uploaded))
	} else if len(result.Results) > 0 {
		failedPaths := make([]string, 0, len(result.Results))
		for _, item := range result.Results {
			failedPaths = append(failedPaths, filepath.Join(dir, item.Target))
		}
		setAudit(c, "upload", "audit.file.uploaded_file", summarizePaths(failedPaths))
	} else {
		setAudit(c, "upload", "audit.file.uploaded_to", dir)
	}
	response.OK(c, result)
}

func uploadPathParts(name string) []string {
	if len(name) > 8192 {
		return nil
	}
	parts := strings.Split(name, "/")
	for _, part := range parts {
		if !nameValid(part) {
			return nil
		}
	}
	return parts
}

func makeUploadDirectories(dir string, parts []string) error {
	for _, name := range parts {
		dir = filepath.Join(dir, name)
		e := os.Mkdir(dir, 0755)
		if e == nil {
			e = os.Chmod(dir, 0755)
			inheritParentOwner(dir)
		} else if os.IsExist(e) {
			info, err := os.Lstat(dir)
			e = err
			if e == nil && !info.IsDir() {
				e = localize.Error("error.upload_directory_already_exists_with_the_same")
			}
		}
		if e != nil {
			return e
		}
	}
	return nil
}
