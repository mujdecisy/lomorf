package test3

import (
	"math"
	"math/bits"
)

const PI float64 = 3.141592653589793
const TWOPI float64 = 6.283185307179586

func Cos(x float64) float64 {
	x = _modFloat(x, TWOPI)
	if x > PI {
		x -= TWOPI
	}
	term := 1.0
	total := 1.0
	x2 := (x * x)
	for i := 1; i < 10; i++ {
		term *= (-x2 / float64((((2 * i) - 1) * (2 * i))))
		total += term
	}
	return total
}

func Sin(x float64) float64 {
	return Cos((x - (PI / 2.0)))
}

func Sqrt(x float64) float64 {
	if x <= 0.0 {
		return 0.0
	}
	guess := x
	for _i1 := 0; _i1 < 25; _i1++ {
		guess = (0.5 * (guess + (x / guess)))
	}
	return guess
}

func NextPowerOf2(n int) int {
	if n == 0 {
		return 1
	}
	return int(math.Pow(float64(2), float64(_bitLength((n - 1)))))
}

func TakeStrided(x []complex128, start int, step int) []complex128 {
	out := []complex128{}
	i := start
	for i < len(x) {
		out = append(out, x[i])
		i += step
	}
	return out
}

func FftRecursive(x []complex128) []complex128 {
	n := len(x)
	if n <= 1 {
		return x
	}
	even := FftRecursive(TakeStrided(x, 0, 2))
	odd := FftRecursive(TakeStrided(x, 1, 2))
	combined := _sliceRepeat([]complex128{complex(0, 0)}, n)
	halfN := (n / 2)
	for k := 0; k < halfN; k++ {
		angle := ((-TWOPI * float64(k)) / float64(n))
		twiddle := (complex(Cos(angle), Sin(angle)) * odd[k])
		combined[k] = (even[k] + twiddle)
		combined[(k + halfN)] = (even[k] - twiddle)
	}
	return combined
}

func ComputeFftZeroImport(signal []float64, durationSec float64) ([]float64, []float64) {
	origN := len(signal)
	if (origN == 0) || (durationSec <= float64(0)) {
		return []float64{}, []float64{}
	}
	fs := (float64(origN) / durationSec)
	meanVal := (_sum(signal) / float64(origN))
	signalAc := func() []float64 {
		_res := []float64{}
		for _, val := range signal {
			_res = append(_res, (val - meanVal))
		}
		return _res
	}()
	var windowed []float64
	if origN > 1 {
		windowed = func() []float64 {
			_res := []float64{}
			for _, i := range _range(origN) {
				_res = append(_res, (signalAc[i] * (0.5 * (1.0 - Cos(((TWOPI * float64(i)) / float64((origN - 1))))))))
			}
			return _res
		}()
	} else {
		windowed = signalAc
	}
	acf := 2.0
	paddedN := NextPowerOf2(origN)
	paddedSignal := _sliceConcat(windowed, _sliceRepeat([]float64{0.0}, (paddedN-origN)))
	paddedComplex := func() []complex128 {
		_res := []complex128{}
		for _, v := range paddedSignal {
			_res = append(_res, complex(v, 0.0))
		}
		return _res
	}()
	fftComplex := FftRecursive(paddedComplex)
	halfN := (paddedN / 2)
	freqs := []float64{}
	amplitudes := []float64{}
	for k := 0; k < (halfN + 1); k++ {
		freq := ((float64(k) * fs) / float64(paddedN))
		c := fftComplex[k]
		mag := Sqrt(((real(c) * real(c)) + (imag(c) * imag(c))))
		amp := (((2.0 * acf) / float64(origN)) * mag)
		if (k == 0) || (k == halfN) {
			amp /= 2.0
		}
		freqs = append(freqs, freq)
		amplitudes = append(amplitudes, amp)
	}
	return freqs, amplitudes
}

func _range(args ...int) []int {
	start, stop, step := 0, 0, 1
	switch len(args) {
	case 1:
		stop = args[0]
	case 2:
		start, stop = args[0], args[1]
	case 3:
		start, stop, step = args[0], args[1], args[2]
	}
	var res []int
	if step > 0 {
		for i := start; i < stop; i += step {
			res = append(res, i)
		}
	} else if step < 0 {
		for i := start; i > stop; i += step {
			res = append(res, i)
		}
	}
	return res
}

func _modFloat(a, b float64) float64 {
	r := math.Mod(a, b)
	if (r < 0 && b > 0) || (r > 0 && b < 0) {
		r += b
	}
	return r
}

func _bitLength(n int) int {
	if n < 0 {
		n = -n
	}
	return bits.Len(uint(n))
}

func _sliceConcat[T any](a, b []T) []T {
	res := make([]T, 0, len(a)+len(b))
	res = append(res, a...)
	res = append(res, b...)
	return res
}

func _sliceRepeat[T any](s []T, n int) []T {
	if n <= 0 || len(s) == 0 {
		return []T{}
	}
	res := make([]T, 0, len(s)*n)
	for i := 0; i < n; i++ {
		res = append(res, s...)
	}
	return res
}

func _sum[T ~int | ~float64 | ~complex128](items []T) T {
	var total T
	for _, v := range items {
		total += v
	}
	return total
}
