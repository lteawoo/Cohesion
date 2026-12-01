package fsops

import "golang.org/x/sys/unix"

// A POSIX default ACL is retained by child directories irrespective of the
// creation mode, and therefore applies equally through the staging directory.
func checkStagingParent(uintptr) error { return nil }

// Linux extended access ACLs are included by Flistxattr as system.posix_acl_access.
func preservePlatformMetadata(_ int, _ *unix.Stat_t, _ int, _ *unix.Stat_t) error { return nil }
