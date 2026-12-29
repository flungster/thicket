// Package upgrade holds the upgrade-path test of M7-T05: every committed
// db/fixtures/<tag>.sql.gz is restored, migrated to HEAD and checked for its
// data (engineering-standards §3.5). The test itself is build-tagged
// integration; this file only carries the package documentation.
package upgrade
