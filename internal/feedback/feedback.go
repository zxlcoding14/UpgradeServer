// Package feedback holds the domain types for user problem reports: the text
// description, optional contact fields (phone/QQ/WeChat), and attachments
// (screenshots / short videos). Contact fields are encrypted at rest by the
// httpapi layer via internal/pii, so this package never sees plaintext secrets
// beyond validation.
package feedback

import "time"

// Status is the lifecycle of a feedback ticket.
type Status string

const (
	StatusNew        Status = "new"
	StatusProcessing Status = "processing"
	StatusResolved   Status = "resolved"
)

// Valid reports whether s is a known status.
func (s Status) Valid() bool {
	return s == StatusNew || s == StatusProcessing || s == StatusResolved
}

// AttachmentKind is the class of an uploaded attachment.
type AttachmentKind string

const (
	KindScreenshot AttachmentKind = "screenshot"
	KindVideo      AttachmentKind = "video"
)

// Feedback is one user report plus its (decrypted-at-read-time) contact fields.
type Feedback struct {
	ID            int64        `json:"id"`
	DeviceID      string       `json:"device_id"`
	Product       string       `json:"product"`
	Channel       string       `json:"channel"`
	Arch          string       `json:"arch"`
	AppVersion    string       `json:"app_version"`
	Content       string       `json:"content"`
	ContactPhone  string       `json:"contact_phone"`
	ContactQQ     string       `json:"contact_qq"`
	ContactWechat string       `json:"contact_wechat"`
	Status        Status       `json:"status"`
	IP            string       `json:"ip,omitempty"`
	UserAgent     string       `json:"user_agent,omitempty"`
	CreatedAt     time.Time    `json:"created_at"`
	Attachments   []Attachment `json:"attachments,omitempty"`
}

// Attachment is the metadata of one uploaded file. The bytes themselves live in
// a filestore.Store under StorageKey, never in the database.
type Attachment struct {
	ID         int64          `json:"id"`
	FeedbackID int64          `json:"feedback_id"`
	Kind       AttachmentKind `json:"kind"`
	Filename   string         `json:"filename"`
	Mime       string         `json:"mime"`
	Size       int64          `json:"size"`
	StorageKey string         `json:"storage_key"`
	SHA256     string         `json:"sha256"`
	CreatedAt  time.Time      `json:"created_at"`
}

// ListQuery filters and pages the admin feedback list. Pagination is a
// descending (created_at, id) cursor: Before is the exclusive upper bound id.
type ListQuery struct {
	Product string
	Status  Status
	Limit   int
	Before  int64
}

// ListResult is one page of the feedback list.
type ListResult struct {
	Items      []Feedback
	HasMore    bool
	NextBefore int64 // id of the last item in this page (cursor for the next)
}

// AllowedExtension reports whether ext (lowercased, no dot) is accepted for
// kind. It is a coarse gate; the authoritative check is Sniff's magic bytes.
func AllowedExtension(kind AttachmentKind, ext string) bool {
	switch kind {
	case KindScreenshot:
		switch ext {
		case "png", "jpg", "jpeg", "gif", "webp", "bmp":
			return true
		}
	case KindVideo:
		switch ext {
		case "mp4", "webm":
			return true
		}
	}
	return false
}

// MimeForKind returns the canonical MIME type for a sniffed (kind, ext) pair.
func MimeForKind(ext string) string {
	switch ext {
	case "png":
		return "image/png"
	case "jpg", "jpeg":
		return "image/jpeg"
	case "gif":
		return "image/gif"
	case "webp":
		return "image/webp"
	case "bmp":
		return "image/bmp"
	case "mp4":
		return "video/mp4"
	case "webm":
		return "video/webm"
	}
	return "application/octet-stream"
}

// Sniff classifies a file by its leading magic bytes. ext is the canonical
// lowercased extension. ok is false when the bytes match no known format.
func Sniff(head []byte) (kind AttachmentKind, ext string, ok bool) {
	if len(head) >= 8 && head[0] == 0x89 && head[1] == 0x50 && head[2] == 0x4E && head[3] == 0x47 {
		return KindScreenshot, "png", true
	}
	if len(head) >= 3 && head[0] == 0xFF && head[1] == 0xD8 && head[2] == 0xFF {
		return KindScreenshot, "jpg", true
	}
	if len(head) >= 4 && head[0] == 'G' && head[1] == 'I' && head[2] == 'F' && head[3] == '8' {
		return KindScreenshot, "gif", true
	}
	if len(head) >= 12 && string(head[0:4]) == "RIFF" && string(head[8:12]) == "WEBP" {
		return KindScreenshot, "webp", true
	}
	if len(head) >= 2 && head[0] == 'B' && head[1] == 'M' {
		return KindScreenshot, "bmp", true
	}
	if len(head) >= 8 && string(head[4:8]) == "ftyp" {
		return KindVideo, "mp4", true
	}
	if len(head) >= 4 && head[0] == 0x1A && head[1] == 0x45 && head[2] == 0xDF && head[3] == 0xA3 {
		return KindVideo, "webm", true
	}
	return "", "", false
}
