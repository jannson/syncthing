# Global Path-Order Index

This document describes the compatibility and repair strategy for the
derived global path-order index used by on-demand directory listing.

## Purpose

Syncthing's global metadata remains the authoritative namespace truth. The
path-order index is a derived DB view over that global metadata. It exists to
make direct child listing of a directory proportional to the number of direct
children instead of the full recursive subtree size.

The index must never become the source of truth for file existence, deletion,
version selection, or conflict resolution.

## Key Properties

- Global version metadata is authoritative.
- The path-order index is rebuildable from global metadata.
- Missing, stale, or extra path-order entries must not delete or invent global
  files.
- Directory listing can use the index as a fast path only after DB-level
  maintenance has a way to detect and repair drift.
- The index stores truncated file metadata, matching existing list-oriented DB
  APIs.

## Migration Strategy

The current implementation does not require a DB schema bump. Existing
databases simply do not have `KeyTypeGlobalPathOrder` entries.

On metadata check, Syncthing compares the derived path-order index against the
authoritative global metadata for the folder:

- `Missing`: a visible global file has no matching path-order entry.
- `Extra`: a path-order entry has no matching visible global file.
- `Mismatched`: the path-order key and value disagree, or the stored value does
  not match the authoritative global metadata.

If any drift is found, Syncthing deletes the path-order prefix for the folder
and rebuilds it from global metadata in a write transaction.

This keeps older databases compatible while avoiding a mandatory one-time
migration step during open. The first metadata recheck for a folder with no
path-order index will detect missing entries and rebuild the derived index.

## Startup Compatibility

The path-order repair is connected to the existing metadata check path, not to
every directory list operation. This keeps the steady-state list path fast and
avoids surprise writes from read-only list callers.

The metadata check path already runs when:

- stored metadata is missing or inconsistent;
- local sequence verification fails;
- metadata is older than the configured recheck interval;
- explicit DB repair is requested.

The path-order check runs after global metadata repair and before metadata
recalculation. This order matters:

- global metadata repair can remove broken global entries;
- path-order repair must rebuild from the repaired global truth;
- metadata counts do not depend on path-order entries.

### Compatibility Gate

The startup compatibility rule is:

1. Old database with no path-order keys: accept open, then rebuild on metadata
   check before using the index as a trusted list source.
2. Database with partial path-order keys: detect `Missing`, rebuild the folder
   prefix from global metadata, and retry future list calls against the rebuilt
   derived index.
3. Database with extra path-order keys: detect `Extra`, delete the folder
   path-order prefix, rebuild from global metadata, and never delete global
   metadata because of the extra derived key.
4. Database with mismatched key/value: detect `Mismatched`, rebuild, and keep
   global metadata authoritative for version and conflict decisions.

If this gate fails, the caller must treat path-order listing as unavailable
instead of silently falling back to an inconsistent derived namespace. A later
repair pass can rebuild the index because all data needed for rebuild lives in
global metadata.

## Failure Handling

If path-order check or rebuild fails, metadata loading fails with a wrapped
error. This is intentional: using a known-bad derived namespace index would make
on-demand listing unreliable.

The rebuild operation is idempotent:

1. Delete the folder's path-order prefix.
2. Iterate visible global metadata.
3. Insert one path-order entry per visible global file.

If the process stops before commit, the DB transaction should leave the
previous committed state intact. A later metadata check can retry.

## Performance Model

For a directory with `C` direct children and `D` recursive descendants:

- path-order child listing should read approximately `C + 1` entries;
- prefix scan plus direct-child filtering reads approximately `C + D` entries.

Large deep trees are the important case for on-demand file browsing. A UI that
opens `root` should not need to read every file under `root/subdir/...`.

Benchmarks in `lib/db/benchmark_test.go` compare:

- `BenchmarkGlobalPathOrderChildrenDeepTree`
- `BenchmarkGlobalPrefixDirectChildrenDeepTree`
- `BenchmarkGlobalPathOrderChildrenLargeTree`
- `BenchmarkGlobalPrefixDirectChildrenLargeTree`
- `BenchmarkGlobalPathOrderChildrenHugeTree`
- `BenchmarkGlobalPrefixDirectChildrenHugeTree`
- `BenchmarkGlobalPrefixSubtreeLargeTree`
- `BenchmarkGlobalPathStatLargeTree`

The benchmark fixture has a directory with direct files, direct directories,
and many nested files below those direct directories.

The huge fixture intentionally creates a much larger sibling/deep-descendant
mix so regressions are visible before on-demand UI folders reach production
scale. These benchmarks are not correctness tests for version merge; they only
measure derived index lookup cost.

## Operational Risks

- A bug in key ordering can hide direct children or include grandchildren.
- A bug in index maintenance can leave extra or missing entries after global
  version changes.
- A future key format change can make existing derived keys unreadable.
- A rebuild on a very large folder can be expensive, so it must remain outside
  the hot list path.

The current mitigation is explicit check/rebuild. If the key format changes in
the future, the implementation can either force a DB schema migration or keep
the same check/rebuild behavior and let metadata recheck repair the derived
index.

## Non-Goals

- The path-order index does not change Syncthing conflict detection.
- The path-order index does not change global version selection.
- The path-order index does not represent local materialization state.
- The path-order index does not replace folder metadata counters.
