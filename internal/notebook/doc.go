// Package notebook is the kbnook domain: notebooks of notes kept in the Open
// Knowledge Format (OKF v0.2), with search and architecture decision records
// on top.
//
// A notebook is one OKF bundle, a note is one OKF concept document, and a
// note's ID is its OKF concept ID: the path of its file inside the bundle
// without the ".md" suffix. The package imports neither MCP nor any storage
// driver; it reaches persistence through the Store interface.
package notebook
