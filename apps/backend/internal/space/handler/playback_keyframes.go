package handler

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
	"time"
)

const sourceQuality = -1

func mediaTime(t float64) string { return strconv.FormatFloat(t, 'f', 6, 64) }

// Source HLS uses independent requests. Copying at arbitrary six-second offsets
// would repeat frames back to the preceding keyframe and break seeking.
func sourceSegmentCuts(ctx context.Context, file *os.File, start, duration float64) []float64 {
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil
	}
	probeCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	args := []string{"-v", "error", "-select_streams", "V:0", "-show_packets", "-show_entries", "packet=pts_time,flags", "-of", "csv=p=0"}
	packets, err := mediaCommand(probeCtx, "ffprobe", file, 8<<20, append(args, inputArgs()...)...)
	if err != nil {
		return nil
	}
	return keyframeCuts(packets, start, duration)
}

func keyframeCuts(packets []byte, start, duration float64) []float64 {
	const maxGap = 24 // Bound the size and latency of a single source segment.
	var cuts []float64
	scanner := bufio.NewScanner(bytes.NewReader(packets))
	for scanner.Scan() {
		stamp, flags, ok := strings.Cut(scanner.Text(), ",")
		if !ok || !strings.HasPrefix(flags, "K") {
			continue
		}
		pts, err := strconv.ParseFloat(stamp, 64)
		if err != nil || math.IsNaN(pts) || math.IsInf(pts, 0) {
			return nil
		}
		position := pts - start
		if len(cuts) == 0 {
			if math.Abs(position) > 0.5 {
				return nil
			}
			cuts = []float64{0}
			continue
		}
		last := cuts[len(cuts)-1]
		if position-last > maxGap {
			return nil
		}
		if position-last >= segmentSeconds && position < duration {
			cuts = append(cuts, position)
		}
	}
	if scanner.Err() != nil || len(cuts) == 0 || duration-cuts[len(cuts)-1] > maxGap {
		return nil
	}
	return append(cuts, duration)
}
