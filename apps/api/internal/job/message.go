package job

import "errors"

// defaultMessage is what a failed job shows when its handler chose nothing.
const defaultMessage = "The job failed."

// messageError is an error with a message for the job's creator.
type messageError struct {
	error
	message string
}

func (e messageError) Unwrap() error { return e.error }

// WithMessage attaches the text that GET /jobs/{jobId} shows when err fails the
// job. The creator need not be an admin, so it must hold no SQL, file paths or
// page content; the log has err itself.
func WithMessage(err error, message string) error {
	return messageError{error: err, message: message}
}

// PublicMessage is the text to show for a job that failed with err.
func PublicMessage(err error) string {
	var e messageError
	if errors.As(err, &e) {
		return e.message
	}
	return defaultMessage
}
