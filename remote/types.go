package remote

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/apex/log"

	"github.com/pterodactyl/wings/parser"
)

const (
	SftpAuthPassword  = SftpAuthRequestType("password")
	SftpAuthPublicKey = SftpAuthRequestType("public_key")
)

// A generic type allowing for easy binding use when making requests to API
// endpoints that only expect a singular argument or something that would not
// benefit from being a typed struct.
//
// Inspired by gin.H, same concept.
type d map[string]interface{}

// Same concept as d, but a map of strings, used for querying GET requests.
type q map[string]string

type ClientOption func(c *client)

type Pagination struct {
	CurrentPage uint `json:"current_page"`
	From        uint `json:"from"`
	LastPage    uint `json:"last_page"`
	PerPage     uint `json:"per_page"`
	To          uint `json:"to"`
	Total       uint `json:"total"`
}

// ServerConfigurationResponse holds the server configuration data returned from
// the Panel. When a server process is started, Wings communicates with the
// Panel to fetch the latest build information as well as get all the details
// needed to parse the given Egg.
//
// This means we do not need to hit Wings each time part of the server is
// updated, and the Panel serves as the source of truth at all times. This also
// means if a configuration is accidentally wiped on Wings we can self-recover
// without too much hassle, so long as Wings is aware of what servers should
// exist on it.
type ServerConfigurationResponse struct {
	Settings             json.RawMessage       `json:"settings"`
	ProcessConfiguration *ProcessConfiguration `json:"process_configuration"`
}

// InstallationScript defines installation script information for a server
// process. This is used when a server is installed for the first time, and when
// a server is marked for re-installation.
type InstallationScript struct {
	ContainerImage string            `json:"container_image"`
	Entrypoint     string            `json:"entrypoint"`
	Script         string            `json:"script"`
	Environment    map[string]string `json:"environment"`
}

// RawServerData is a raw response from the API for a server.
type RawServerData struct {
	Uuid                 string          `json:"uuid"`
	Settings             json.RawMessage `json:"settings"`
	ProcessConfiguration json.RawMessage `json:"process_configuration"`
}

type SftpAuthRequestType string

// SftpAuthRequest defines the request details that are passed along to the Panel
// when determining if the credentials provided to Wings are valid.
type SftpAuthRequest struct {
	Type          SftpAuthRequestType `json:"type"`
	User          string              `json:"username"`
	Pass          string              `json:"password"`
	IP            string              `json:"ip"`
	SessionID     []byte              `json:"session_id"`
	ClientVersion []byte              `json:"client_version"`
}

// SftpAuthResponse is returned by the Panel when a pair of SFTP credentials
// is successfully validated. This will include the specific server that was
// matched as well as the permissions that are assigned to the authenticated
// user for the SFTP subsystem.
type SftpAuthResponse struct {
	Server      string   `json:"server"`
	User        string   `json:"user"`
	Permissions []string `json:"permissions"`
}

type OutputLineMatcher struct {
	// raw string to match against. This may or may not be prefixed with
	// `regex:` which indicates we want to match against the regex expression.
	raw []byte
	reg *regexp.Regexp
}

// Matches determines if the provided byte string matches the given regex or
// raw string provided to the matcher.
func (olm *OutputLineMatcher) Matches(s []byte) bool {
	if olm.reg == nil {
		return bytes.Contains(s, olm.raw)
	}
	return olm.reg.Match(s)
}

// String returns the matcher's raw comparison string.
func (olm *OutputLineMatcher) String() string {
	return string(olm.raw)
}

// Extract returns the named capture groups from the first match of the
// matcher's regex against s. It returns nil for a plain substring matcher
// (no regex) or when the line does not match, so callers must treat a nil
// result as "no structured data available".
func (olm *OutputLineMatcher) Extract(s []byte) map[string]string {
	if olm.reg == nil {
		return nil
	}

	match := olm.reg.FindSubmatch(s)
	if match == nil {
		return nil
	}

	groups := make(map[string]string)
	for i, name := range olm.reg.SubexpNames() {
		if i == 0 || name == "" {
			continue
		}
		groups[name] = string(match[i])
	}

	return groups
}

// UnmarshalJSON unmarshals the startup lines into individual structs for easier
// matching abilities.
func (olm *OutputLineMatcher) UnmarshalJSON(data []byte) error {
	var r string
	if err := json.Unmarshal(data, &r); err != nil {
		return err
	}

	olm.raw = []byte(r)
	if bytes.HasPrefix(olm.raw, []byte("regex:")) && len(olm.raw) > 6 {
		r, err := regexp.Compile(strings.TrimPrefix(string(olm.raw), "regex:"))
		if err != nil {
			log.WithField("error", err).WithField("raw", string(olm.raw)).Warn("failed to compile output line marked as being regex")
		}
		olm.reg = r
	}

	return nil
}

// ProcessStopConfiguration defines what is used when stopping an instance.
type ProcessStopConfiguration struct {
	Type  string `json:"type"`
	Value string `json:"value"`
}

// ProcessConfiguration defines the process configuration for a given server
// instance. This sets what Wings is looking for to mark a server as done
// starting what to do when stopping, and what changes to make to the
// configuration file for a server.
type ProcessConfiguration struct {
	Startup struct {
		Done            []*OutputLineMatcher `json:"done"`
		UserInteraction []string             `json:"user_interaction"`
		StripAnsi       bool                 `json:"strip_ansi"`
	} `json:"startup"`
	Stop               ProcessStopConfiguration   `json:"stop"`
	ConfigurationFiles []parser.ConfigurationFile `json:"configs"`
	PlayerEvents       PlayerEventConfiguration   `json:"player_events"`
}

// PlayerEventConfiguration is the panel-served set of console-line matchers
// used to detect player joins and failed joins. Wings evaluates these but
// knows nothing about their meaning; the panel owns every pattern.
type PlayerEventConfiguration struct {
	Join       []*OutputLineMatcher `json:"join"`
	FailedJoin []*FailedJoinMatcher `json:"failed_join"`
}

// FailedJoinMatcher pairs a console-line matcher with the panel's reason code
// for the rejection it represents. Matchers are evaluated in the order the
// panel sends them, so the panel places its catch-all last.
type FailedJoinMatcher struct {
	Code    string
	Matcher *OutputLineMatcher
}

// UnmarshalJSON reads the panel's {"code": "...", "match": "..."} shape,
// reusing OutputLineMatcher's own unmarshalling for the match expression.
func (f *FailedJoinMatcher) UnmarshalJSON(data []byte) error {
	var raw struct {
		Code  string             `json:"code"`
		Match *OutputLineMatcher `json:"match"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}

	f.Code = raw.Code
	f.Matcher = raw.Match

	return nil
}

type BackupRemoteUploadResponse struct {
	Parts    []string `json:"parts"`
	PartSize int64    `json:"part_size"`
}

type BackupPart struct {
	ETag       string `json:"etag"`
	PartNumber int    `json:"part_number"`
}

type BackupRequest struct {
	Checksum     string       `json:"checksum"`
	ChecksumType string       `json:"checksum_type"`
	Size         int64        `json:"size"`
	Successful   bool         `json:"successful"`
	Parts        []BackupPart `json:"parts"`
}

type InstallStatusRequest struct {
	Successful bool `json:"successful"`
	Reinstall  bool `json:"reinstall"`
}

// CrashReportRequest is sent to the Panel when a server process is detected
// in a crashed state, so the Panel can generate a crash report for it.
// UptimeSeconds is 0 when the process uptime could not be captured.
type CrashReportRequest struct {
	ExitCode      uint32    `json:"exit_code"`
	OOMKilled     bool      `json:"oom_killed"`
	UptimeSeconds int64     `json:"uptime_seconds"`
	OccurredAt    time.Time `json:"occurred_at"`
}

// PlayerEventRequest is one detected player join or failed join, sent to the
// Panel in batches. Code and Reason are populated only for failed joins.
type PlayerEventRequest struct {
	Event      string    `json:"event"`
	Code       string    `json:"code,omitempty"`
	Player     string    `json:"player"`
	Reason     string    `json:"reason,omitempty"`
	Line       string    `json:"line"`
	OccurredAt time.Time `json:"occurred_at"`
}

// PlayerEventBatch is the body of a player-events callback.
type PlayerEventBatch struct {
	Events []PlayerEventRequest `json:"events"`
}

// ModpackInstallResultRequest reports the terminal outcome of one native
// modpack/version install attempt back to the panel. The panel fences on
// InstallID, so a stale or duplicate report is harmless. Error is the
// sanitized human-readable message and ErrorCode its stable machine
// classification: stop_failed, sync_failed, clean_failed, download_failed,
// extract_failed, finalize_failed, timeout, or internal_error. Both are
// empty on a successful attempt.
type ModpackInstallResultRequest struct {
	InstallID  string `json:"install_id"`
	Successful bool   `json:"successful"`
	Error      string `json:"error"`
	ErrorCode  string `json:"error_code"`
	DurationMs int64  `json:"duration_ms"`
}

// SetupApplyResultRequest reports the terminal outcome of one native guided
// setup launch attempt back to the panel. The panel fences on SetupID, so
// a stale or duplicate report is harmless. ErrorCode is one of stop_failed,
// apply_failed, start_failed, timeout, or internal_error, empty on success.
type SetupApplyResultRequest struct {
	SetupID    string `json:"setup_id"`
	Successful bool   `json:"successful"`
	Error      string `json:"error"`
	ErrorCode  string `json:"error_code"`
	DurationMs int64  `json:"duration_ms"`
}
