package crocgodyl

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime/multipart"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type Limits struct {
	Memory      int64  `json:"memory"`
	Swap        int64  `json:"swap"`
	Disk        int64  `json:"disk"`
	IO          int64  `json:"io"`
	CPU         int64  `json:"cpu"`
	Threads     string `json:"threads"`
	OOMDisabled bool   `json:"oom_disabled"`
}

type FeatureLimits struct {
	Allocations int `json:"allocations"`
	Backups     int `json:"backups"`
	Databases   int `json:"databases"`
}

type ClientServer struct {
	ServerOwner bool   `json:"server_owner"`
	Identifier  string `json:"identifier"`
	UUID        string `json:"uuid"`
	InternalID  int    `json:"internal_id"`
	Name        string `json:"name"`
	Node        string `json:"node"`
	SFTP        struct {
		IP   string `json:"ip"`
		Port int64  `json:"port"`
	} `json:"sftp_details"`
	Description      string        `json:"description"`
	Limits           Limits        `json:"limits"`
	Invocation       string        `json:"invocation"`
	DockerImage      string        `json:"docker_image"`
	EggFeatures      []string      `json:"egg_features"`
	FeatureLimits    FeatureLimits `json:"feature_limits"`
	Status           string        `json:"status"`
	Suspended        bool          `json:"is_suspended"`
	Installing       bool          `json:"is_installing"`
	Transferring     bool          `json:"is_transferring"`
	UnderMaintenance bool          `json:"is_node_under_maintenance"`
}

func (c *Client) GetServers() ([]*ClientServer, error) {
	req := c.newRequest("GET", "", nil)
	res, err := c.Http.Do(req)
	if err != nil {
		return nil, err
	}

	buf, err := validate(res)
	if err != nil {
		return nil, err
	}

	var model struct {
		Data []struct {
			Attributes *ClientServer `json:"attributes"`
		} `json:"data"`
	}
	if err = json.Unmarshal(buf, &model); err != nil {
		return nil, err
	}

	servers := make([]*ClientServer, 0, len(model.Data))
	for _, s := range model.Data {
		servers = append(servers, s.Attributes)
	}

	return servers, nil
}

func (c *Client) GetServer(identifier string) (*ClientServer, error) {
	req := c.newRequest("GET", "/servers/"+identifier, nil)
	res, err := c.Http.Do(req)
	if err != nil {
		return nil, err
	}

	buf, err := validate(res)
	if err != nil {
		return nil, err
	}

	var model struct {
		Attributes ClientServer `json:"attributes"`
	}
	if err = json.Unmarshal(buf, &model); err != nil {
		return nil, err
	}

	return &model.Attributes, err
}

type WebSocketAuth struct {
	Socket string `json:"socket"`
	Token  string `json:"token"`
}

func (c *Client) GetServerWebSocket(identifier string, query url.Values) (*WebSocketAuth, error) {
	u := fmt.Sprintf("/servers/%s/websocket", identifier)
	if query != nil {
		u += "?" + query.Encode()
	}

	req := c.newRequest("GET", u, nil)
	res, err := c.Http.Do(req)
	if err != nil {
		return nil, err
	}

	buf, err := validate(res)
	if err != nil {
		return nil, err
	}

	var model struct {
		Data WebSocketAuth `json:"data"`
	}
	if err = json.Unmarshal(buf, &model); err != nil {
		return nil, err
	}

	return &model.Data, nil
}

type ResourceUsage struct {
	MemoryBytes    int64   `json:"memory_bytes"`
	DiskBytes      int64   `json:"disk_bytes"`
	CPUAbsolute    float64 `json:"cpu_absolute"`
	NetworkRxBytes int64   `json:"network_rx_bytes"`
	NetworkTxBytes int64   `json:"network_tx_bytes"`
	Uptime         int64   `json:"uptime"`
}

type Resources struct {
	State     string        `json:"current_state,omitempty"`
	Suspended bool          `json:"is_suspended"`
	Usage     ResourceUsage `json:"resources"`
}

func (c *Client) GetServerResources(identifier string) (*Resources, error) {
	req := c.newRequest("GET", fmt.Sprintf("/servers/%s/resources", identifier), nil)
	res, err := c.Http.Do(req)
	if err != nil {
		return nil, err
	}

	buf, err := validate(res)
	if err != nil {
		return nil, err
	}

	var model struct {
		Attributes Resources `json:"attributes"`
	}
	if err = json.Unmarshal(buf, &model); err != nil {
		return nil, err
	}

	return &model.Attributes, nil
}

func (c *Client) SendServerCommand(identifier, command string) error {
	data, _ := json.Marshal(map[string]string{"command": command})
	body := bytes.Buffer{}
	body.Write(data)

	req := c.newRequest("POST", fmt.Sprintf("/servers/%s/command", identifier), &body)
	res, err := c.Http.Do(req)
	if err != nil {
		return err
	}

	_, err = validate(res)
	return err
}

func (c *Client) SetServerPowerState(identifier, state string) error {
	data, _ := json.Marshal(map[string]string{"signal": state})
	body := bytes.Buffer{}
	body.Write(data)

	req := c.newRequest("POST", fmt.Sprintf("/servers/%s/power", identifier), &body)
	res, err := c.Http.Do(req)
	if err != nil {
		return err
	}

	_, err = validate(res)
	return err
}

type ClientDatabase struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Username string `json:"username"`
	Host     struct {
		Address string `json:"address"`
		Port    int64  `json:"port"`
	} `json:"host"`
	ConnectionsFrom string `json:"connections_from"`
	MaxConnections  int    `json:"max_connections"`
	Relationships   struct {
		Password struct {
			Object     string `json:"object"`
			Attributes struct {
				Password string `json:"password"`
			} `json:"attributes"`
		} `json:"password"`
	} `json:"relationships"`
}

func (c *Client) GetServerDatabases(identifier string) ([]*ClientDatabase, error) {
	req := c.newRequest("GET", fmt.Sprintf("/servers/%s/databases?include=password", identifier), nil)
	res, err := c.Http.Do(req)
	if err != nil {
		return nil, err
	}

	buf, err := validate(res)
	if err != nil {
		return nil, err
	}

	var model struct {
		Data []struct {
			Attributes *ClientDatabase `json:"attributes"`
		} `json:"data"`
	}
	if err = json.Unmarshal(buf, &model); err != nil {
		return nil, err
	}

	dbs := make([]*ClientDatabase, 0, len(model.Data))
	for _, d := range model.Data {
		dbs = append(dbs, d.Attributes)
	}

	return dbs, nil
}

func (c *Client) CreateDatabase(identifier, remote, database string) (*ClientDatabase, error) {
	data, _ := json.Marshal(map[string]string{"remote": remote, "database": database})
	body := bytes.Buffer{}
	body.Write(data)

	req := c.newRequest("POST", fmt.Sprintf("/servers/%s/databases", identifier), &body)
	res, err := c.Http.Do(req)
	if err != nil {
		return nil, err
	}

	buf, err := validate(res)
	if err != nil {
		return nil, err
	}

	var model struct {
		Attributes ClientDatabase `json:"attributes"`
	}
	if err = json.Unmarshal(buf, &model); err != nil {
		return nil, err
	}

	return &model.Attributes, nil
}

func (c *Client) RotateDatabasePassword(identifier, id string) (*ClientDatabase, error) {
	req := c.newRequest("POST", fmt.Sprintf("/servers/%s/databases/%s/rotate-password", identifier, id), nil)
	res, err := c.Http.Do(req)
	if err != nil {
		return nil, err
	}

	buf, err := validate(res)
	if err != nil {
		return nil, err
	}

	var model struct {
		Attributes ClientDatabase `json:"attributes"`
	}
	if err = json.Unmarshal(buf, &model); err != nil {
		return nil, err
	}

	return &model.Attributes, nil
}

func (c *Client) DeleteDatabase(identifier, id string) error {
	req := c.newRequest("DELETE", fmt.Sprintf("/servers/%s/databases/%s", identifier, id), nil)
	res, err := c.Http.Do(req)
	if err != nil {
		return err
	}

	_, err = validate(res)
	return err
}

type File struct {
	Name       string     `json:"name"`
	Mode       string     `json:"mode"`
	ModeBits   string     `json:"mode_bits"`
	Size       int64      `json:"size"`
	IsFile     bool       `json:"is_file"`
	IsSymlink  bool       `json:"is_symlink"`
	MimeType   string     `json:"mimetype"`
	CreatedAt  *time.Time `json:"created_at"`
	ModifiedAt *time.Time `json:"modified_at,omitempty"`
}

// ListedFile contains file metadata and its decoded mode.
type ListedFile struct {
	File
	FileMode fs.FileMode
}

const (
	maxFileListingBytes    = 8 << 20
	maxDownloadURLBytes    = 64 << 10
	maxCompressResultBytes = 64 << 10
)

func (c *Client) GetServerFiles(identifier, root string) ([]*File, error) {
	req := c.newRequest("GET", fmt.Sprintf("/servers/%s/files/list?directory=%s", identifier, url.QueryEscape(root)), nil)
	res, err := c.Http.Do(req)
	if err != nil {
		return nil, err
	}

	buf, err := validate(res)
	if err != nil {
		return nil, err
	}

	var model struct {
		Data []struct {
			Attributes *File `json:"attributes"`
		} `json:"data"`
	}
	if err = json.Unmarshal(buf, &model); err != nil {
		return nil, err
	}

	files := make([]*File, 0, len(model.Data))
	for _, f := range model.Data {
		files = append(files, f.Attributes)
	}

	return files, nil
}

// ListServerFiles lists the entries in the specified server directory.
// The directory is an unescaped path relative to the server root; "." denotes the root.
// Unexpected HTTP statuses are reported as *FileResponseError.
func (c *Client) ListServerFiles(ctx context.Context, identifier, directory string) ([]*ListedFile, error) {
	if !validServerPath(directory) {
		return nil, errors.New("invalid server directory path")
	}
	// Wings treats the path as virtual rather than a physical volume path.
	// The trailing slash protects significant whitespace from Panel's trimmer.
	directoryArg := "./"
	if directory != "." {
		directoryArg += directory + "/"
	}
	type attributes struct {
		File
		IsFile    *bool `json:"is_file"`
		IsSymlink *bool `json:"is_symlink"`
	}
	var listing ObjectList[*attributes]
	if err := c.readFileResponse(ctx, identifier, "list", url.Values{"directory": {directoryArg}}, maxFileListingBytes, &listing); err != nil {
		return nil, err
	}
	if listing.Object != "list" || listing.Data == nil {
		return nil, errors.New("invalid server directory listing")
	}
	files := make([]*ListedFile, 0, len(listing.Data))
	for _, item := range listing.Data {
		entry := item.Attributes
		if item.Object != "file_object" || entry == nil || entry.IsFile == nil || entry.IsSymlink == nil ||
			entry.Name == "." || strings.Contains(entry.Name, "/") || !validServerPath(entry.Name) {
			return nil, errors.New("invalid server directory entry")
		}
		mode, ok := parseFileMode(entry.Mode)
		if !ok {
			return nil, errors.New("invalid server directory entry")
		}
		entry.File.IsFile = *entry.IsFile
		entry.File.IsSymlink = *entry.IsSymlink
		files = append(files, &ListedFile{File: entry.File, FileMode: mode})
	}
	return files, nil
}

// GetServerFileDownloadURL requests a signed URL for an unescaped path relative
// to the server root without listing the directory or fetching the file.
// Unexpected HTTP statuses are reported as *FileResponseError.
func (c *Client) GetServerFileDownloadURL(ctx context.Context, identifier, file string) (string, error) {
	if file == "." || !validServerPath(file) {
		return "", errors.New("invalid server file path")
	}
	// Panel applies rawurldecode after query decoding and trimming.
	query := url.Values{"file": {url.PathEscape("./" + file)}}
	var signed Object[struct {
		URL string `json:"url"`
	}]
	if err := c.readFileResponse(ctx, identifier, "download", query, maxDownloadURLBytes, &signed); err != nil {
		return "", err
	}
	link := signed.Attributes.URL
	target, err := url.Parse(link)
	if signed.Object != "signed_url" || err != nil || !validFileHTTPURL(target) ||
		target.Path != "/download/file" || strings.ContainsFunc(link, unicode.IsSpace) {
		return "", errors.New("invalid signed server file URL")
	}
	params, err := url.ParseQuery(target.RawQuery)
	if err != nil || params.Get("token") == "" {
		return "", errors.New("invalid signed server file URL query")
	}
	return link, nil
}

func validServerPath(name string) bool {
	return fs.ValidPath(name) && !strings.ContainsRune(name, '\x00')
}

func parseFileMode(raw string) (fs.FileMode, bool) {
	const permissions = "rwxrwxrwx"
	if len(raw) <= len(permissions) {
		return 0, false
	}
	flags, bits := raw[:len(raw)-len(permissions)], raw[len(raw)-len(permissions):]
	var mode fs.FileMode
	// Wings uses fs.FileMode.String, whose flag order is fixed.
	if flags != "-" {
		const modeFlags = "dalTLDpSugct?"
		flagBits := [...]fs.FileMode{
			fs.ModeDir, fs.ModeAppend, fs.ModeExclusive, fs.ModeTemporary,
			fs.ModeSymlink, fs.ModeDevice, fs.ModeNamedPipe, fs.ModeSocket,
			fs.ModeSetuid, fs.ModeSetgid, fs.ModeCharDevice, fs.ModeSticky, fs.ModeIrregular,
		}
		next := 0
		for i := range flags {
			index := strings.IndexByte(modeFlags[next:], flags[i])
			if index < 0 {
				return 0, false
			}
			mode |= flagBits[next+index]
			next += index + 1
		}
	}
	for i := range bits {
		switch bits[i] {
		case '-':
		case permissions[i]:
			mode |= 1 << (len(permissions) - 1 - i)
		default:
			return 0, false
		}
	}
	return mode, true
}

func validFileHTTPURL(target *url.URL) bool {
	host := target.Hostname()
	if (target.Scheme != "http" && target.Scheme != "https") || host == "" ||
		target.User != nil || strings.HasSuffix(target.Host, ":") {
		return false
	}
	if strings.HasPrefix(target.Host, "[") {
		addr, err := netip.ParseAddr(host)
		if err != nil || !addr.Is6() {
			return false
		}
	} else if strings.ContainsAny(host, ":[]") {
		return false
	}
	if port := target.Port(); port != "" {
		_, err := strconv.ParseUint(port, 10, 16)
		return err == nil
	}
	return true
}

func (c *Client) readFileResponse(ctx context.Context, identifier, operation string, query url.Values, limit int64, dst any) error {
	data, err := c.readFileResponseBody(ctx, http.MethodGet, identifier, operation, query, nil, limit)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, dst); err != nil {
		return errors.New("invalid server file response JSON")
	}
	return nil
}

func (c *Client) readFileResponseBody(ctx context.Context, method, identifier, operation string, query url.Values, requestBody io.Reader, limit int64) ([]byte, error) {
	base, err := url.Parse(c.PanelURL)
	if err != nil || !validFileHTTPURL(base) || base.RawQuery != "" || base.ForceQuery || base.Fragment != "" {
		return nil, errors.New("invalid panel URL")
	}
	if identifier == "" || identifier == "." || identifier == ".." || strings.ContainsAny(identifier, "/\x00") {
		return nil, errors.New("invalid server identifier")
	}
	target := base.JoinPath(clientAPIPath, "servers", url.PathEscape(identifier), "files", operation)
	target.RawQuery = query.Encode()
	req, err := c.newRequestWithContext(ctx, method, target.String(), requestBody)
	if err != nil || c.Http == nil {
		return nil, errors.New("could not prepare server file request")
	}
	if method == http.MethodPost {
		// A file mutation must not supply a replayable request body.
		req.GetBody = nil
	}

	client := *c.Http
	transport := client.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	client.Transport = fileTransport{transport}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fileIOError(err, "server file request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, &FileResponseError{StatusCode: resp.StatusCode}
	}

	var body io.Reader = resp.Body
	switch strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Encoding"))) {
	case "", "identity":
	case "gzip":
		// The default transport decompresses gzip, but a custom one may not.
		decoded, err := gzip.NewReader(body)
		if err != nil {
			return nil, fileIOError(err, "could not decode server file response")
		}
		defer decoded.Close()
		body = decoded
	default:
		return nil, errors.New("unsupported server file response encoding")
	}
	data, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil {
		return nil, fileIOError(err, "could not read server file response")
	}
	if int64(len(data)) > limit {
		return nil, errors.New("server file response exceeds size limit")
	}
	return data, nil
}

type fileTransport struct {
	http.RoundTripper
}

func (t fileTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.RoundTripper.RoundTrip(req)
	if err != nil || resp == nil || resp.StatusCode < 300 || resp.StatusCode >= 400 || resp.Header.Get("Location") == "" {
		return resp, err
	}

	// net/http parses Location before invoking CheckRedirect. Hiding it on a
	// response copy leaves even a malformed redirect available as an HTTP status.
	result := *resp
	result.Header = resp.Header.Clone()
	result.Header.Del("Location")
	return &result, nil
}

func (t fileTransport) CancelRequest(req *http.Request) {
	// Retain net/http's timeout fallback for transports with legacy cancellation.
	if transport, ok := t.RoundTripper.(interface{ CancelRequest(*http.Request) }); ok {
		transport.CancelRequest(req)
	}
}

func fileIOError(err error, message string) error {
	switch {
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	default:
		return errors.New(message)
	}
}

func (c *Client) GetServerFileContents(identifier, file string) ([]byte, error) {
	req := c.newRequest("GET", fmt.Sprintf("/servers/%s/files/contents?file=%s", identifier, url.PathEscape(file)), nil)
	req.Header.Set("Accept", "application/json,text/plain")

	res, err := c.Http.Do(req)
	if err != nil {
		return nil, err
	}

	return validate(res)
}

// Downloader holds a signed URL and its local destination name.
type Downloader struct {
	client *Client
	// Name is a single local filename, relative to the working directory.
	Name string
	// Path is the original, unescaped Panel path; it is not a local destination.
	Path string
	url  string
}

func (d *Downloader) Client() *Client {
	return d.client
}

func (d *Downloader) URL() string {
	return d.url
}

// Execute downloads to Name without overwriting an existing entry.
// If writing fails, the newly created destination may contain a partial file.
func (d *Downloader) Execute() error {
	name, err := localDownloadName(d.Name)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(".")
	if err != nil {
		return err
	}
	defer root.Close()
	if _, err := root.Lstat(name); err == nil {
		return fs.ErrExist
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	res, err := d.client.Http.Get(d.URL())
	if err != nil {
		return fileIOError(err, "server file download failed")
	}
	defer res.Body.Close()

	if res.StatusCode != http.StatusOK {
		return &FileResponseError{StatusCode: res.StatusCode}
	}

	file, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}

	_, copyErr := io.Copy(file, res.Body)
	if copyErr != nil {
		copyErr = fileIOError(copyErr, "could not write downloaded file")
	}
	return errors.Join(copyErr, file.Close())
}

func localDownloadName(name string) (string, error) {
	if name == "." || strings.Contains(name, "/") {
		return "", errors.New("invalid local download filename")
	}
	local, err := filepath.Localize(name)
	if err != nil {
		return "", errors.New("invalid local download filename")
	}
	if runtime.GOOS == "windows" && !validWindowsDownloadName(local) {
		return "", errors.New("invalid local download filename")
	}
	return local, nil
}

func validWindowsDownloadName(name string) bool {
	if strings.TrimRight(name, ". ") != name || strings.ContainsFunc(name, func(r rune) bool {
		return r < ' ' || strings.ContainsRune(`<>"|?*`, r)
	}) {
		return false
	}
	// Localize's device check for names with extensions depends on the Windows version.
	stem, _, hasExtension := strings.Cut(name, ".")
	if !hasExtension {
		return true
	}
	stem = strings.TrimRight(stem, " ")
	if stem == "" {
		return true
	}
	_, err := filepath.Localize(stem)
	return err == nil
}

// DownloadServerFile prepares a downloader only for a uniquely matched regular
// file in its parent directory and a basename valid on the local platform.
func (c *Client) DownloadServerFile(identifier, file string) (*Downloader, error) {
	relative := strings.TrimPrefix(file, "/")
	if relative == "." || !validServerPath(relative) {
		return nil, errors.New("invalid server file path")
	}
	name := path.Base(relative)
	local, err := localDownloadName(name)
	if err != nil {
		return nil, err
	}
	ctx := context.Background()
	files, err := c.ListServerFiles(ctx, identifier, path.Dir(relative))
	if err != nil {
		return nil, err
	}

	var match *ListedFile
	for _, f := range files {
		if f.Name != name {
			continue
		}
		if match != nil {
			return nil, errors.New("ambiguous server file name")
		}
		match = f
	}
	if match == nil || !match.IsFile || match.IsSymlink || !match.FileMode.IsRegular() || match.MimeType == "inode/directory" {
		return nil, errors.New("no regular server file at the requested path")
	}

	link, err := c.GetServerFileDownloadURL(ctx, identifier, relative)
	if err != nil {
		return nil, err
	}

	return &Downloader{
		client: c,
		Name:   local,
		Path:   file,
		url:    link,
	}, nil
}

type RenameDescriptor struct {
	Root  string `json:"root"`
	Files []struct {
		From string `json:"from"`
		To   string `json:"to"`
	} `json:"files"`
}

func (c *Client) RenameServerFiles(identifier string, files RenameDescriptor) error {
	data, _ := json.Marshal(files)
	body := bytes.Buffer{}
	body.Write(data)

	req := c.newRequest("PUT", fmt.Sprintf("/servers/%s/files/rename", identifier), &body)
	res, err := c.Http.Do(req)
	if err != nil {
		return err
	}

	_, err = validate(res)
	return err
}

func (c *Client) CopyServerFile(identifier, location string) error {
	data, _ := json.Marshal(map[string]string{"location": location})
	body := bytes.Buffer{}
	body.Write(data)

	req := c.newRequest("POST", fmt.Sprintf("/servers/%s/files/copy", identifier), &body)
	res, err := c.Http.Do(req)
	if err != nil {
		return err
	}

	_, err = validate(res)
	return err
}

func (c *Client) WriteServerFileBytes(identifier, name, header string, content []byte) error {
	body := bytes.Buffer{}
	body.Write(content)

	req := c.newRequest("POST", fmt.Sprintf("/servers/%s/files/write?file=%s", identifier, url.QueryEscape(name)), &body)
	req.Header.Set("Content-Type", header)
	res, err := c.Http.Do(req)
	if err != nil {
		return err
	}

	_, err = validate(res)
	return err
}

func (c *Client) WriteServerFile(identifier, name, content string) error {
	return c.WriteServerFileBytes(identifier, name, "text/plain", []byte(content))
}

type CompressDescriptor struct {
	Root  string   `json:"root"`
	Files []string `json:"files"`
}

func (c *Client) CompressServerFiles(identifier string, files CompressDescriptor) error {
	data, _ := json.Marshal(files)
	body := bytes.Buffer{}
	body.Write(data)

	req := c.newRequest("POST", fmt.Sprintf("/servers/%s/files/compress", identifier), &body)
	res, err := c.Http.Do(req)
	if err != nil {
		return err
	}

	_, err = validate(res)
	return err
}

// CompressServerFilesWithResult sends the selection as supplied and returns
// metadata for the resulting regular archive file. It requires HTTP 200,
// limits the decoded response to 64 KiB, and reports other statuses as
// *FileResponseError without following redirects.
func (c *Client) CompressServerFilesWithResult(ctx context.Context, identifier string, files CompressDescriptor) (*File, error) {
	payload, err := json.Marshal(files)
	if err != nil {
		return nil, errors.New("could not encode server file compression selection")
	}
	data, err := c.readFileResponseBody(ctx, http.MethodPost, identifier, "compress", nil, bytes.NewReader(payload), maxCompressResultBytes)
	if err != nil {
		return nil, err
	}
	type attributes struct {
		File
		IsFile    *bool `json:"is_file"`
		IsSymlink *bool `json:"is_symlink"`
	}
	var result Object[*attributes]
	if !utf8.Valid(data) || json.Unmarshal(data, &result) != nil || result.Object != "file_object" || result.Attributes == nil {
		return nil, errors.New("invalid server file compression result")
	}
	entry := result.Attributes
	if entry.IsFile == nil || !*entry.IsFile || entry.IsSymlink == nil || *entry.IsSymlink ||
		entry.Name == "." || strings.Contains(entry.Name, "/") || !validServerPath(entry.Name) {
		return nil, errors.New("invalid server file compression attributes")
	}
	entry.File.IsFile = *entry.IsFile
	entry.File.IsSymlink = *entry.IsSymlink
	return &entry.File, nil
}

type DecompressDescriptor struct {
	Root string `json:"root"`
	File string `json:"file"`
}

func (c *Client) DecompressServerFile(identifier string, file DecompressDescriptor) error {
	data, _ := json.Marshal(file)
	body := bytes.Buffer{}
	body.Write(data)

	req := c.newRequest("POST", fmt.Sprintf("/servers/%s/files/decompress", identifier), &body)
	res, err := c.Http.Do(req)
	if err != nil {
		return err
	}

	_, err = validate(res)
	return err
}

type DeleteFilesDescriptor struct {
	Root  string   `json:"root"`
	Files []string `json:"files"`
}

func (c *Client) DeleteServerFiles(identifier string, files DeleteFilesDescriptor) error {
	data, _ := json.Marshal(files)
	body := bytes.Buffer{}
	body.Write(data)

	req := c.newRequest("POST", fmt.Sprintf("/servers/%s/files/delete", identifier), &body)
	res, err := c.Http.Do(req)
	if err != nil {
		return err
	}

	_, err = validate(res)
	return err
}

type CreateFolderDescriptor struct {
	Root string `json:"root"`
	Name string `json:"name"`
}

func (c *Client) CreateServerFileFolder(identifier string, file CreateFolderDescriptor) error {
	data, _ := json.Marshal(file)
	body := bytes.Buffer{}
	body.Write(data)

	req := c.newRequest("POST", fmt.Sprintf("/servers/%s/files/create-folder", identifier), &body)
	res, err := c.Http.Do(req)
	if err != nil {
		return err
	}

	_, err = validate(res)
	return err
}

type ChmodDescriptor struct {
	Root  string `json:"root"`
	Files []struct {
		File string `json:"file"`
		Mode uint32 `json:"mode"`
	} `json:"files"`
}

func (c *Client) ChmodServerFiles(identifier string, files ChmodDescriptor) error {
	data, _ := json.Marshal(files)
	body := bytes.Buffer{}
	body.Write(data)

	req := c.newRequest("POST", fmt.Sprintf("/servers/%s/files/chmod", identifier), &body)
	res, err := c.Http.Do(req)
	if err != nil {
		return err
	}

	_, err = validate(res)
	return err
}

type PullDescriptor struct {
	URL        string `json:"url"`
	Directory  string `json:"directory,omitempty"`
	Filename   string `json:"filename,omitempty"`
	UseHeader  bool   `json:"use_header,omitempty"`
	Foreground bool   `json:"foreground,omitempty"`
}

func (c *Client) PullServerFile(identifier string, file PullDescriptor) error {
	data, _ := json.Marshal(file)
	body := bytes.Buffer{}
	body.Write(data)

	req := c.newRequest("POST", fmt.Sprintf("/servers/%s/files/pull", identifier), &body)
	res, err := c.Http.Do(req)
	if err != nil {
		return err
	}

	_, err = validate(res)
	return err
}

type Uploader struct {
	client *Client
	url    string
	Path   string
}

func (u *Uploader) Client() *Client {
	return u.client
}

func (u *Uploader) URL() string {
	return u.url
}

func (u *Uploader) Execute() error {
	if u.Path == "" {
		return errors.New("no file path has been specified")
	}

	info, err := os.Stat(u.Path)
	if err != nil {
		if os.IsNotExist(err) {
			return errors.New("file path does not exist")
		}

		return err
	}

	if info.IsDir() {
		return errors.New("path must go to a file not a directory")
	}

	file, err := os.Open(u.Path)
	if err != nil {
		return err
	}
	defer file.Close()

	body := bytes.Buffer{}
	writer := multipart.NewWriter(&body)
	part, _ := writer.CreateFormFile("files", info.Name())
	io.Copy(part, file)
	writer.Close()

	res, err := u.client.Http.Post(u.URL(), writer.FormDataContentType(), &body)
	if err != nil {
		return err
	}

	if res.StatusCode != 200 {
		return fmt.Errorf("recieved an unexpected response: %s", res.Status)
	}

	return nil
}

func (c *Client) GetUploadUrl(identifier string) (string, error) {
	req := c.newRequest("GET", fmt.Sprintf("/servers/%s/files/upload", identifier), nil)
	res, err := c.Http.Do(req)
	if err != nil {
		return "", err
	}

	buf, err := validate(res)
	if err != nil {
		return "", err
	}

	var model struct {
		Attributes struct {
			URL string `json:"url"`
		} `json:"attributes"`
	}
	if err = json.Unmarshal(buf, &model); err != nil {
		return "", err
	}

	return model.Attributes.URL, nil
}

func (c *Client) UploadServerFile(identifier string) (*Uploader, error) {
	uploadUrl, err := c.GetUploadUrl(identifier)
	if err != nil {
		return nil, err
	}

	up := &Uploader{client: c, url: uploadUrl}
	return up, nil
}

type AllocationAttributes struct {
	ID      int64  `json:"id"`
	IP      string `json:"ip"`
	IPAlias string `json:"ip_alias"`
	Port    int64  `json:"port"`
	Notes   string `json:"notes"`
	Default bool   `json:"is_default"`
}

func (c *Client) GetAllocations(identifier string) ([]*AllocationAttributes, error) {
	req := c.newRequest("GET", fmt.Sprintf("/servers/%s", identifier), nil)
	res, err := c.Http.Do(req)
	if err != nil {
		return nil, err
	}

	buf, err := validate(res)
	if err != nil {
		return nil, err
	}

	var model struct {
		Attributes struct {
			Relationships struct {
				Allocations struct {
					Data []struct {
						Allocations *AllocationAttributes `json:"attributes"`
					} `json:"data"`
				} `json:"allocations"`
			} `json:"relationships"`
		} `json:"attributes"`
	}

	if err = json.Unmarshal(buf, &model); err != nil {
		return nil, err
	}

	allocations := make([]*AllocationAttributes, 0, len(model.Attributes.Relationships.Allocations.Data))
	for _, s := range model.Attributes.Relationships.Allocations.Data {
		allocations = append(allocations, s.Allocations)
	}

	return allocations, nil
}

func (c *Client) CreateAllocation(identifier string) (*AllocationAttributes, error) {
	req := c.newRequest("POST", fmt.Sprintf("/servers/%s/network/allocations", identifier), nil)
	res, err := c.Http.Do(req)
	if err != nil {
		return nil, err
	}

	buf, err := validate(res)
	if err != nil {
		return nil, err
	}

	var model struct {
		Allocations *AllocationAttributes `json:"attributes"`
	}

	if err = json.Unmarshal(buf, &model); err != nil {
		return nil, err
	}

	return model.Allocations, nil
}

func (c *Client) ChangeNotes(identifier string, allocationID int64, notes string) (*AllocationAttributes, error) {
	data, _ := json.Marshal(map[string]string{"notes": notes})
	body := bytes.Buffer{}
	body.Write(data)

	req := c.newRequest("POST", fmt.Sprintf("/servers/%s/network/allocations/%d", identifier, allocationID), &body)
	res, err := c.Http.Do(req)
	if err != nil {
		return nil, err
	}

	buf, err := validate(res)
	if err != nil {
		return nil, err
	}

	var model struct {
		Allocations *AllocationAttributes `json:"attributes"`
	}

	if err = json.Unmarshal(buf, &model); err != nil {
		return nil, err
	}

	return model.Allocations, nil
}

func (c *Client) MakePrimary(identifier string, allocationID int64) (*AllocationAttributes, error) {
	req := c.newRequest("POST", fmt.Sprintf("/servers/%s/network/allocations/%d/primary", identifier, allocationID), nil)
	res, err := c.Http.Do(req)
	if err != nil {
		return nil, err
	}

	buf, err := validate(res)
	if err != nil {
		return nil, err
	}

	var model struct {
		Allocations *AllocationAttributes `json:"attributes"`
	}

	if err = json.Unmarshal(buf, &model); err != nil {
		return nil, err
	}

	return model.Allocations, nil
}

func (c *Client) DeleteAllocation(identifier string, allocationID int64) error {
	req := c.newRequest("DELETE", fmt.Sprintf("/servers/%s/network/allocations/%d", identifier, allocationID), nil)
	res, err := c.Http.Do(req)
	if err != nil {
		return err
	}

	_, err = validate(res)
	return err
}

type Meta struct {
	StartupCommand    string            `json:"startup_command"`
	DockerImages      map[string]string `json:"docker_images"`
	RawStartupCommand string            `json:"raw_startup_command"`
}

func (c *Client) GetStartupInfo(identifier string) (*Meta, error) {
	req := c.newRequest("GET", fmt.Sprintf("/servers/%s/startup", identifier), nil)
	res, err := c.Http.Do(req)
	if err != nil {
		return nil, err
	}

	buf, err := validate(res)
	if err != nil {
		return nil, err
	}

	var model struct {
		Meta Meta `json:"meta"`
	}

	if err = json.Unmarshal(buf, &model); err != nil {
		return nil, err
	}

	return &model.Meta, nil
}

func (c *Client) UpdateDockerImage(identifier string, dockerImage string) error {
	data, _ := json.Marshal(map[string]string{"docker_image": dockerImage})
	body := bytes.Buffer{}
	body.Write(data)

	req := c.newRequest("PUT", fmt.Sprintf("/servers/%s/settings/docker-image", identifier), &body)
	res, err := c.Http.Do(req)
	if err != nil {
		return err
	}

	_, err = validate(res)
	return err
}

type StartupEggVariable struct {
	Name         string `json:"name"`
	Description  string `json:"description"`
	EnvVariable  string `json:"env_variable"`
	DefaultValue string `json:"default_value"`
	ServerValue  string `json:"server_value"`
	IsEditable   bool   `json:"is_editable"`
	Rules        string `json:"rules"`
}

func (c *Client) GetVariables(identifier string) ([]*StartupEggVariable, error) {
	req := c.newRequest("GET", fmt.Sprintf("/servers/%s/startup", identifier), nil)
	res, err := c.Http.Do(req)
	if err != nil {
		return nil, err
	}

	buf, err := validate(res)
	if err != nil {
		return nil, err
	}

	var model struct {
		Data []struct {
			Attributes *StartupEggVariable `json:"attributes"`
		} `json:"data"`
	}

	if err = json.Unmarshal(buf, &model); err != nil {
		return nil, err
	}

	var variables []*StartupEggVariable
	for _, s := range model.Data {
		variables = append(variables, s.Attributes)
	}

	return variables, nil
}

func (c *Client) PutVariable(identifier, key, value string) error {
	data, _ := json.Marshal(map[string]string{"key": key, "value": value})
	body := bytes.Buffer{}
	body.Write(data)

	req := c.newRequest("PUT", fmt.Sprintf("/servers/%s/startup/variable", identifier), &body)
	res, err := c.Http.Do(req)
	if err != nil {
		return err
	}

	_, err = validate(res)
	return err
}

func (c *Client) Reinstall(identifier string) error {
	req := c.newRequest("POST", fmt.Sprintf("/servers/%s/settings/reinstall", identifier), nil)
	res, err := c.Http.Do(req)
	if err != nil {
		return err
	}

	_, err = validate(res)
	return err
}

type Cron struct {
	DayOfWeek  string `json:"day_of_week"`
	DayOfMonth string `json:"day_of_month"`
	Hour       string `json:"hour"`
	Minute     string `json:"minute"`
	Month      string `json:"month"`
}

type ClientSchedule struct {
	ID             int        `json:"id"`
	Name           string     `json:"name"`
	Cron           Cron       `json:"cron"`
	IsActive       bool       `json:"is_active"`
	IsProcessing   bool       `json:"is_processing"`
	OnlyWhenOnline bool       `json:"only_when_online"`
	LastRunAt      *time.Time `json:"last_run_at"`
	NextRunAt      time.Time  `json:"next_run_at"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

func (c *Client) GetSchedules(identifier string) ([]*ClientSchedule, error) {
	req := c.newRequest("GET", fmt.Sprintf("/servers/%s/schedules", identifier), nil)
	res, err := c.Http.Do(req)
	if err != nil {
		return nil, err
	}

	buf, err := validate(res)
	if err != nil {
		return nil, err
	}

	var model ObjectList[*ClientSchedule]
	if err = json.Unmarshal(buf, &model); err != nil {
		return nil, err
	}

	return model.Objects(), nil
}

func (c *Client) GetSchedule(identifier string, scheduleID int64) (*ClientSchedule, error) {
	req := c.newRequest("GET", fmt.Sprintf("/servers/%s/schedules/%d", identifier, scheduleID), nil)
	res, err := c.Http.Do(req)
	if err != nil {
		return nil, err
	}

	buf, err := validate(res)
	if err != nil {
		return nil, err
	}

	var model Object[ClientSchedule]
	if err = json.Unmarshal(buf, &model); err != nil {
		return nil, err
	}

	return &model.Attributes, nil
}

type UpdateScheduleParams struct {
	DayOfMonth     string `json:"day_of_month"`
	DayOfWeek      string `json:"day_of_week"`
	Hour           string `json:"hour"`
	IsActive       bool   `json:"is_active"`
	Minute         string `json:"minute"`
	Month          string `json:"month"`
	Name           string `json:"name"`
	OnlyWhenOnline bool   `json:"only_when_online"`
}

func (c *Client) CreateSchedule(identifier string, newSchedule UpdateScheduleParams) (*ClientSchedule, error) {
	data, _ := json.Marshal(newSchedule)
	body := bytes.Buffer{}
	body.Write(data)

	req := c.newRequest("POST", fmt.Sprintf("/servers/%s/schedules", identifier), &body)
	res, err := c.Http.Do(req)
	if err != nil {
		return nil, err
	}

	buf, err := validate(res)
	if err != nil {
		return nil, err
	}

	var model Object[ClientSchedule]
	if err = json.Unmarshal(buf, &model); err != nil {
		return nil, err
	}

	return &model.Attributes, nil
}

func (c *Client) UpdateSchedule(identifier string, updatedSchedule UpdateScheduleParams, scheduleID int64) error {
	data, _ := json.Marshal(updatedSchedule)
	body := bytes.Buffer{}
	body.Write(data)

	req := c.newRequest("POST", fmt.Sprintf("/servers/%s/schedules/%d", identifier, scheduleID), &body)
	res, err := c.Http.Do(req)
	if err != nil {
		return err
	}

	_, err = validate(res)
	return err
}

func (c *Client) ExecuteSchedule(identifier string, scheduleID int64) error {
	req := c.newRequest("POST", fmt.Sprintf("/servers/%s/schedules/%d/execute", identifier, scheduleID), nil)
	res, err := c.Http.Do(req)
	if err != nil {
		return err
	}

	_, err = validate(res)
	return err
}

func (c *Client) DeleteSchedule(identifier string, scheduleID int64) error {
	req := c.newRequest("DELETE", fmt.Sprintf("/servers/%s/schedules/%d", identifier, scheduleID), nil)
	res, err := c.Http.Do(req)
	if err != nil {
		return err
	}

	_, err = validate(res)
	return err
}

type TasksInfo struct {
	Action     string `json:"action"`
	Payload    string `json:"payload"`
	TimeOffset int    `json:"time_offset"`
}

type TasksData struct {
	Id                int       `json:"id"`
	SequenceId        int       `json:"sequence_id"`
	Action            string    `json:"action"`
	Payload           string    `json:"payload"`
	TimeOffset        int       `json:"time_offset"`
	IsQueued          bool      `json:"is_queued"`
	ContinueOnFailure bool      `json:"continue_on_failure"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

func (c *Client) GetScheduleTasks(identifier string, scheduleID int64) ([]*TasksData, error) {
	req := c.newRequest("GET", fmt.Sprintf("/servers/%s/schedules/%d", identifier, scheduleID), nil)
	res, err := c.Http.Do(req)
	if err != nil {
		return nil, err
	}

	buf, err := validate(res)
	if err != nil {
		return nil, err
	}

	var model struct {
		Attributes struct {
			Relationships struct {
				Tasks struct {
					Data []struct {
						Attributes *TasksData `json:"attributes"`
					} `json:"data"`
				} `json:"tasks"`
			} `json:"relationships"`
		} `json:"attributes"`
	}

	if err = json.Unmarshal(buf, &model); err != nil {
		return nil, err
	}

	var tasks []*TasksData
	for _, s := range model.Attributes.Relationships.Tasks.Data {
		tasks = append(tasks, s.Attributes)
	}

	return tasks, nil
}

type Task struct {
	Action            string `json:"action"`
	ContinueOnFailure bool   `json:"continue_on_failure"`
	Payload           string `json:"payload"`
	TimeOffset        int    `json:"time_offset"`
}

func (c *Client) CreateScheduleTasks(identifier string, scheduleID int64, task Task) error {
	data, _ := json.Marshal(task)
	body := bytes.Buffer{}
	body.Write(data)

	req := c.newRequest("POST", fmt.Sprintf("/servers/%s/schedules/%d/tasks", identifier, scheduleID), &body)
	res, err := c.Http.Do(req)
	if err != nil {
		return err
	}

	_, err = validate(res)
	return err
}

func (c *Client) UpdateScheduleTasks(identifier string, scheduleID int64, taskID int64, task Task) error {
	data, _ := json.Marshal(task)
	body := bytes.Buffer{}
	body.Write(data)

	req := c.newRequest("POST", fmt.Sprintf("/servers/%s/schedules/%d/tasks/%d", identifier, scheduleID, taskID), &body)
	res, err := c.Http.Do(req)
	if err != nil {
		return err
	}

	_, err = validate(res)
	return err
}

func (c *Client) DeleteScheduleTask(identifier string, scheduleID int64, taskID int64) error {
	req := c.newRequest("DELETE", fmt.Sprintf("/servers/%s/schedules/%d/tasks/%d", identifier, scheduleID, taskID), nil)
	res, err := c.Http.Do(req)
	if err != nil {
		return err
	}

	_, err = validate(res)
	return err
}

type ClientBackup struct {
	Uuid         string     `json:"uuid"`
	Name         string     `json:"name"`
	IgnoredFiles []string   `json:"ignored_files"`
	Checksum     string     `json:"checksum"`
	Bytes        int        `json:"bytes"`
	CreatedAt    time.Time  `json:"created_at"`
	CompletedAt  *time.Time `json:"completed_at"`
	IsSuccessful bool       `json:"is_successful"`
	IsLocked     bool       `json:"is_locked"`
}

func (c *Client) GetBackups(identifier string) ([]*ClientBackup, error) {
	req := c.newRequest("GET", fmt.Sprintf("/servers/%s/backups", identifier), nil)
	res, err := c.Http.Do(req)
	if err != nil {
		return nil, err
	}

	buf, err := validate(res)
	if err != nil {
		return nil, err
	}

	var model struct {
		Data []struct {
			Attributes *ClientBackup `json:"attributes"`
		} `json:"data"`
	}

	if err = json.Unmarshal(buf, &model); err != nil {
		return nil, err
	}

	var backups []*ClientBackup
	for _, s := range model.Data {
		backups = append(backups, s.Attributes)
	}

	return backups, nil
}

func (c *Client) CreateBackup(identifier string, name string, ignored string, isLocked bool) error {
	backupData := map[string]interface{}{
		"name":      name,
		"ignored":   ignored,
		"is_locked": isLocked,
	}
	data, _ := json.Marshal(backupData)
	body := bytes.Buffer{}
	body.Write(data)

	req := c.newRequest("POST", fmt.Sprintf("/servers/%s/backups", identifier), &body)
	res, err := c.Http.Do(req)
	if err != nil {
		return err
	}

	_, err = validate(res)
	return err
}

func (c *Client) GetBackup(identifier string, backupID string) (*ClientBackup, error) {
	req := c.newRequest("GET", fmt.Sprintf("/servers/%s/backups/%s", identifier, backupID), nil)
	res, err := c.Http.Do(req)
	if err != nil {
		return nil, err
	}

	buf, err := validate(res)
	if err != nil {
		return nil, err
	}

	var model struct {
		Attributes ClientBackup `json:"attributes"`
	}

	if err = json.Unmarshal(buf, &model); err != nil {
		return nil, err
	}

	return &model.Attributes, nil
}

type DownloadBackupURL struct {
	URL string `json:"url"`
}

func (c *Client) DownloadBackup(identifier string, backupID string) (*DownloadBackupURL, error) {
	req := c.newRequest("GET", fmt.Sprintf("/servers/%s/backups/%s/download", identifier, backupID), nil)
	res, err := c.Http.Do(req)
	if err != nil {
		return nil, err
	}

	buf, err := validate(res)
	if err != nil {
		return nil, err
	}

	var model struct {
		Attributes DownloadBackupURL `json:"attributes"`
	}

	if err = json.Unmarshal(buf, &model); err != nil {
		return nil, err
	}

	return &model.Attributes, nil
}

func (c *Client) LockBackup(identifier string, backupID string) error {
	req := c.newRequest("POST", fmt.Sprintf("/servers/%s/backups/%s/lock", identifier, backupID), nil)
	res, err := c.Http.Do(req)
	if err != nil {
		return err
	}

	_, err = validate(res)
	return err
}

func (c *Client) RestoreBackup(identifier string, backupID string, truncate bool) error {
	backupData := map[string]bool{"truncate": truncate}
	data, _ := json.Marshal(backupData)
	body := bytes.Buffer{}
	body.Write(data)

	req := c.newRequest("POST", fmt.Sprintf("/servers/%s/backups/%s/restore", identifier, backupID), &body)
	res, err := c.Http.Do(req)
	if err != nil {
		return err
	}

	_, err = validate(res)
	return err
}

func (c *Client) DeleteBackup(identifier string, backupID string) error {
	req := c.newRequest("DELETE", fmt.Sprintf("/servers/%s/backups/%s", identifier, backupID), nil)
	res, err := c.Http.Do(req)
	if err != nil {
		return err
	}

	_, err = validate(res)
	return err
}
