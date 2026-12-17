# Upstream source and changes

This directory vendors portions of [gowsp/cloud189](https://github.com/gowsp/cloud189/tree/cb51d6aef0bf9dc1e521c7968843350a27af2c77).
The original Apache License 2.0 is in [LICENSE](LICENSE). The pinned upstream
does not contain a separate NOTICE file. Existing source notices are retained.

WingDrive adapted QR authentication, split API scope and request handling, file
operations, upload checkpoints, and recovery on interruption. Modified upstream
files are individually marked. The vendored copy omits the upstream CLI and
includes WingDrive's integration and tests.

## Modified upstream files

- go.mod
- internal/invoker/invoker.go
- internal/invoker/login.go
- internal/invoker/qr_login.go
- pkg/app/api.go
- pkg/app/backend.go
- pkg/app/family_test.go
- pkg/app/login.go
- pkg/app/upload_init.go
- pkg/drive/backend.go
- pkg/drive/drive.go
- pkg/drive/fs_test.go

## Files added in the vendored copy

- pkg/app/range_test.go
- pkg/app/recycle.go
- pkg/app/recycle_test.go
- pkg/app/share.go
- pkg/app/share_test.go
- pkg/drive/selection.go
- pkg/drive/selection_test.go
