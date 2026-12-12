//go:build !windows

package gateway

// killBound is how long the tree kill itself may take: on Unix the group
// is signalled at once.
const killBound = 0
