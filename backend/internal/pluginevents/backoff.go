package pluginevents

import "time"

// retryDelays is the fixed wait after the 1st, 2nd, 3rd and 4th failed try.
var retryDelays = [...]time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute}

// RetryDelay is how long to wait before the next try once triesDone tries have
// failed. After MaxTries failed tries it reports false: the delivery is dead.
func RetryDelay(triesDone int) (time.Duration, bool) {
	if triesDone < 1 || triesDone > len(retryDelays) {
		return 0, false
	}
	return retryDelays[triesDone-1], true
}
