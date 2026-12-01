package fsops

import "golang.org/x/sys/unix"

// Linux extended access ACLs are included by Flistxattr as system.posix_acl_access.
func preservePlatformMetadata(_ int, _ *unix.Stat_t, _ int, _ *unix.Stat_t) error { return nil }
