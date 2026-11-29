// Package vendortree proves which files of a scanned repository belong to a
// tree it ignores and git does not track, so the walk may list them vendor
// without reading them.
//
// It exists so the proof lives apart from the command layer (v0.6
// architecture review): it reads the repository's own ignore patterns
// (repofile.GitIgnore) and git index (gitindex), compares file identity,
// not names, and bounds what it believes:
//
//   - Proofs answers per file (#366, #213). No name is believed, a
//     catch-all pattern proves nothing (#376), past the caps on ignore patterns
//     nothing is proven, and past the scan deadline nothing is proven.
//   - An index that disagrees with the working tree (#380) still proves
//     vendor, but Weight bounds it: vendor that hides more code bytes than
//     discovery reads makes the caller list it as a gap.
//   - Weight also totals the files listed vendor and their bytes, which
//     every report format prints (threat model R9).
//
// It opens nothing itself: the caller hands it a Tree whose reads are
// confined to the scan root.
package vendortree
