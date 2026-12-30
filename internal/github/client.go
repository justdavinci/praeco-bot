package githubapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Client struct {
	base, token string
	http        *http.Client
}

func New(token string) *Client {
	return &Client{base: "https://api.github.com", token: token, http: &http.Client{Timeout: 25 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if req.URL.Host != "api.github.com" {
				return http.ErrUseLastResponse
			}
			if len(via) > 3 {
				return errors.New("too many API redirects")
			}
			return nil
		},
	}}
}

type Error struct {
	Status     int
	Op         string
	RetryAfter string
}

func (e *Error) Error() string { return fmt.Sprintf("GitHub %s: HTTP %d", e.Op, e.Status) }
func IsStatus(err error, status int) bool {
	var e *Error
	return errors.As(err, &e) && e.Status == status
}
func IsConflict(err error) bool { return IsStatus(err, 409) || IsStatus(err, 422) }

func (c *Client) do(ctx context.Context, method, path, etag string, in, out any) (int, string, error) {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return 0, "", err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "Praeco")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return 0, "", fmt.Errorf("GitHub request failed: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotModified {
		return res.StatusCode, res.Header.Get("ETag"), nil
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		// Never include response bodies, tokens or private ledger contents in errors.
		return res.StatusCode, "", &Error{Status: res.StatusCode, Op: method, RetryAfter: res.Header.Get("Retry-After")}
	}
	if out != nil {
		r := io.LimitReader(res.Body, 6<<20)
		if err = json.NewDecoder(r).Decode(out); err != nil {
			return res.StatusCode, "", fmt.Errorf("invalid GitHub response: %w", err)
		}
	}
	return res.StatusCode, res.Header.Get("ETag"), nil
}

func escPath(s string) string {
	parts := strings.Split(s, "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	return strings.Join(parts, "/")
}
func repoPath(repo string) string { return "/repos/" + escPath(repo) }

func (c *Client) RequirePrivate(ctx context.Context, repo string) error {
	var r struct {
		Private  bool `json:"private"`
		Archived bool `json:"archived"`
	}
	_, _, err := c.do(ctx, "GET", repoPath(repo), "", nil, &r)
	if err != nil {
		return err
	}
	if !r.Private {
		return errors.New("refusing to store moderation data in a non-private repository")
	}
	if r.Archived {
		return errors.New("administrative repository is archived")
	}
	return nil
}

// RequirePublic verifies the explicitly configured publication target.
func (c *Client) RequirePublic(ctx context.Context, repo string) error {
	var r struct {
		Private  *bool `json:"private"`
		Archived bool  `json:"archived"`
	}
	_, _, err := c.do(ctx, "GET", repoPath(repo), "", nil, &r)
	if err != nil {
		return err
	}
	if r.Private == nil || *r.Private || r.Archived {
		return errors.New("refusing to update governance in a non-public or archived repository")
	}
	return nil
}

type File struct {
	Content     []byte
	SHA, ETag   string
	NotModified bool
}

func (c *Client) GetFile(ctx context.Context, repo, ref, path, etag string) (File, error) {
	var r struct{ SHA, Content, Encoding, Type string }
	status, next, err := c.do(ctx, "GET", repoPath(repo)+"/contents/"+escPath(path)+"?"+url.Values{"ref": []string{ref}}.Encode(), etag, nil, &r)
	if err != nil {
		return File{}, err
	}
	if status == 304 {
		return File{NotModified: true, ETag: etag}, nil
	}
	if r.Type != "file" || r.Encoding != "base64" {
		return File{}, errors.New("GitHub path is not a small base64-encoded file")
	}
	b, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(r.Content, "\n", ""))
	if err != nil {
		return File{}, errors.New("invalid GitHub file encoding")
	}
	if len(b) > 1<<20 {
		return File{}, errors.New("GitHub file exceeds 1 MiB limit")
	}
	return File{Content: b, SHA: r.SHA, ETag: next}, nil
}
func (c *Client) Head(ctx context.Context, repo, branch string) (string, error) {
	var r struct{ Object struct{ SHA string } }
	_, _, err := c.do(ctx, "GET", repoPath(repo)+"/git/ref/heads/"+escPath(branch), "", nil, &r)
	if err != nil {
		return "", err
	}
	if r.Object.SHA == "" {
		return "", errors.New("branch has no commit")
	}
	return r.Object.SHA, nil
}

// CommitFiles writes all paths in one Git commit. The non-forced ref update
// rejects an intervening branch update rather than overwriting it.
func (c *Client) CommitFiles(ctx context.Context, repo, branch, parent, message string, files map[string]string) error {
	var old struct{ Tree struct{ SHA string } }
	_, _, err := c.do(ctx, "GET", repoPath(repo)+"/git/commits/"+url.PathEscape(parent), "", nil, &old)
	if err != nil {
		return err
	}
	if old.Tree.SHA == "" {
		return errors.New("missing base tree")
	}
	type entry struct {
		Path    string `json:"path"`
		Mode    string `json:"mode"`
		Type    string `json:"type"`
		Content string `json:"content"`
	}
	tree := make([]entry, 0, len(files))
	for path, content := range files {
		tree = append(tree, entry{path, "100644", "blob", content})
	}
	var newTree struct{ SHA string }
	_, _, err = c.do(ctx, "POST", repoPath(repo)+"/git/trees", "", map[string]any{"base_tree": old.Tree.SHA, "tree": tree}, &newTree)
	if err != nil {
		return err
	}
	if newTree.SHA == "" {
		return errors.New("missing new tree")
	}
	var commit struct{ SHA string }
	_, _, err = c.do(ctx, "POST", repoPath(repo)+"/git/commits", "", map[string]any{"message": message, "tree": newTree.SHA, "parents": []string{parent}}, &commit)
	if err != nil {
		return err
	}
	if commit.SHA == "" {
		return errors.New("missing commit SHA")
	}
	_, _, err = c.do(ctx, "PATCH", repoPath(repo)+"/git/refs/heads/"+escPath(branch), "", map[string]any{"sha": commit.SHA, "force": false}, nil)
	return err
}

// Directory lists small directories of file records (not their contents).
// Fail closed at the Contents API limit rather than silently missing admissions.
type Directory struct {
	Files []DirectoryFile
	ETag string
	NotModified bool
}
type DirectoryFile struct {
	Path string `json:"path"`
	Type string `json:"type"`
}
func (c *Client) ListFiles(ctx context.Context,repo,ref,path,etag string) (Directory,error) {
	var files []DirectoryFile
	status,next,err:=c.do(ctx,"GET",repoPath(repo)+"/contents/"+escPath(path)+"?"+url.Values{"ref":[]string{ref}}.Encode(),etag,nil,&files)
	if err!=nil {return Directory{},err}
	if status==304 {return Directory{NotModified:true,ETag:etag},nil}
	if len(files)>=1000 {return Directory{},errors.New("admission directory reached GitHub Contents API limit; archive older records")}
	out:=Directory{ETag:next}
	for _,file:=range files {if file.Type=="file" {out.Files=append(out.Files,file)}}
	return out,nil
}
