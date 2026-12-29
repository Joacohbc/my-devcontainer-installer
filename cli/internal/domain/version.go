package domain

import (
	"strconv"
	"strings"
)

func splitVersion(s string) (main []string, pre string, hasPre bool) {
	core, pre, hasPre := strings.Cut(strings.TrimPrefix(s, "v"), "-")
	return strings.Split(core, "."), pre, hasPre
}

// CompareVersions reports whether version a is older (-1), equal (0) or newer
// (1) than b, honoring pre-release suffixes. A leading "v" is ignored.
func CompareVersions(a, b string) int {
	am, ap, ahas := splitVersion(a)
	bm, bp, bhas := splitVersion(b)
	n := len(am)
	if len(bm) > n {
		n = len(bm)
	}
	for i := 0; i < n; i++ {
		ai, bi := "0", "0"
		if i < len(am) {
			ai = am[i]
		}
		if i < len(bm) {
			bi = bm[i]
		}
		an, aerr := strconv.Atoi(ai)
		bn, berr := strconv.Atoi(bi)
		if aerr == nil && berr == nil {
			if an != bn {
				if an < bn {
					return -1
				}
				return 1
			}
		} else if ai != bi {
			if ai < bi {
				return -1
			}
			return 1
		}
	}
	if !ahas && !bhas {
		return 0
	}
	if !ahas {
		return 1
	}
	if !bhas {
		return -1
	}
	if ap == bp {
		return 0
	}
	if ap < bp {
		return -1
	}
	return 1
}
