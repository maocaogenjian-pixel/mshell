Based on trzsz-go v1.2.0, commit b1eaca3c8a2777cdfcf575964ef34a633c0f0710.
Upstream: https://github.com/trzsz/trzsz-go
License: MIT (see LICENSE). Only runtime package sources are included.

Local changes in trzsz/zmodem.go synchronize progress counters and timer access across the stream and process-exit goroutines. The MShell upload/download race tests reproduce the progress data race in the unmodified release.

Lifecycle fixes initialize transfer writers before publishing the transfer, cancel active transfers on Close, and prevent launching local tools after file selection if the session has already been canceled.

The file chooser titles and ZMODEM progress text are localized in Chinese. The sz argument list includes -- before filenames so leading-dash filenames are treated as files.
