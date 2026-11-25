// Package delivery holds what the messaging packages share when they hand
// a message to a provider: which refusals are final.
package delivery

import "net/http"

// PermanentStatus reports whether a provider's HTTP status means that
// sending the same request again can't succeed: a 4xx status other than
// 408, 409, and 429, which mean a timeout, a conflict, and a rate limit.
func PermanentStatus(status int) bool {
	return status >= 400 && status < 500 && status != http.StatusRequestTimeout && status != http.StatusConflict && status != http.StatusTooManyRequests
}
