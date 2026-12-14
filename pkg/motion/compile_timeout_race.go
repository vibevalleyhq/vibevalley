//go:build race

package motion

import "time"

// The race detector instruments the JS interpreter too. A 13-scene project
// took 55 seconds to load under -race and 2.2 seconds in a normal build.
const defaultCompileTimeout = 2 * time.Minute
