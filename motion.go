package sieve

import (
	"math"
	"time"
)

type tracePoint struct {
	X         float64 `json:"x"`
	Y         float64 `json:"y"`
	ElapsedMS int64   `json:"t"` // milliseconds since the first input
}

const maxTracePoints = 256
const minGestureDuration = 120 * time.Millisecond

// validMotion checks the submitted trace in original image pixels. Horizontal
// displacement moves the piece. Vertical displacement records pointer movement.
func validMotion(points []tracePoint, finalX float64, targetX int, challengeAge, challengeTTL time.Duration) bool {
	if len(points) < 4 || len(points) > maxTracePoints || challengeAge < minGestureDuration || challengeAge >= challengeTTL {
		return false
	}
	first, last := points[0], points[len(points)-1]
	if first != (tracePoint{}) || math.Abs(finalX-float64(targetX)) > 4 || math.Abs(finalX-last.X) > 1 ||
		last.ElapsedMS < minGestureDuration.Milliseconds() || last.ElapsedMS > challengeAge.Milliseconds()+30 || last.ElapsedMS >= challengeTTL.Milliseconds() {
		return false
	}

	// Aggregate very frequent events into time windows before taking derivatives.
	anchor := first
	var minSpeed, maxSpeed, previousSpeed, maxAcceleration, maxDeviation, backtrackDistance float64
	minSpeed = math.Inf(1)
	segments := 0
	chord := math.Hypot(last.X, last.Y)
	if chord == 0 {
		return false
	}
	for i := 1; i < len(points); i++ {
		p, prev := points[i], points[i-1]
		if p.ElapsedMS <= prev.ElapsedMS || p.X < 0 || p.X > boardWidth-pieceSize || math.Abs(p.Y) > boardHeight*3 {
			return false
		}
		dx := p.X - prev.X
		if math.Abs(dx) > 16+2.5*float64(p.ElapsedMS-prev.ElapsedMS) {
			return false
		}
		maxDeviation = max(maxDeviation, math.Abs(last.X*p.Y-last.Y*p.X)/chord)
		if dx < 0 {
			backtrackDistance -= dx
		}
		intervalMS := float64(p.ElapsedMS - anchor.ElapsedMS)
		if intervalMS < 24 && i < len(points)-1 {
			continue
		}
		speed := math.Hypot(p.X-anchor.X, p.Y-anchor.Y) / intervalMS
		minSpeed, maxSpeed = min(minSpeed, speed), max(maxSpeed, speed)
		if segments > 0 {
			smoothed := (previousSpeed + speed) / 2
			maxAcceleration = max(maxAcceleration, math.Abs(smoothed-previousSpeed)/intervalMS)
			previousSpeed = smoothed
		} else {
			previousSpeed = speed
		}
		segments++
		anchor = p
	}
	// A straight path is common on touchscreens and obligatory on a keyboard.
	// Joint evidence matters; one missing feature cannot reject an operation.
	pathDeviates := maxDeviation >= 1.5 || backtrackDistance >= 2
	if segments < 2 || maxSpeed == 0 {
		return false
	}
	speedVaries := maxSpeed-minSpeed >= maxSpeed*0.12
	// Compare acceleration at the observed cadence so slow input is comparable.
	averageIntervalMS := float64(last.ElapsedMS) / float64(segments)
	hasAcceleration := maxAcceleration*averageIntervalMS >= maxSpeed*0.08
	signals := 0
	for _, present := range []bool{pathDeviates, speedVaries, hasAcceleration} {
		if present {
			signals++
		}
	}
	return signals >= 2
}
