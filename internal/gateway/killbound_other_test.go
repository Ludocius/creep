//go:build !windows

package gateway

// killBound is how long the tree kill itself may take: on Unix the whole
// group gets its signal at once.
const killBound = 0
