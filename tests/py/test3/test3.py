PI: float = 3.141592653589793
TWO_PI: float = 6.283185307179586

def _cos(x: float) -> float:
    x = x % TWO_PI
    if x > PI:
        x -= TWO_PI

    term: float = 1.0
    total: float = 1.0
    x2: float = x * x
    for i in range(1, 10):
        term *= -x2 / ((2 * i - 1) * (2 * i))
        total += term
    return total

def _sin(x: float) -> float:
    return _cos(x - (PI / 2.0))

def _sqrt(x: float) -> float:
    if x <= 0.0:
        return 0.0
    guess: float = x
    for _ in range(25):
        guess = 0.5 * (guess + x / guess)
    return guess

def _next_power_of_2(n: int) -> int:
    if n == 0:
        return 1
    return 2 ** (n - 1).bit_length()

def _take_strided(x: list[complex], start: int, step: int) -> list[complex]:
    out: list[complex] = []
    i: int = start
    while i < len(x):
        out.append(x[i])
        i += step
    return out

def _fft_recursive(x: list[complex]) -> list[complex]:
    n: int = len(x)
    if n <= 1:
        return x

    even: list[complex] = _fft_recursive(_take_strided(x, 0, 2))
    odd: list[complex] = _fft_recursive(_take_strided(x, 1, 2))

    combined: list[complex] = [0j] * n
    half_n: int = n // 2
    for k in range(half_n):
        angle: float = -TWO_PI * k / n
        twiddle: complex = complex(_cos(angle), _sin(angle)) * odd[k]
        combined[k] = even[k] + twiddle
        combined[k + half_n] = even[k] - twiddle

    return combined

def compute_fft_zero_import(signal: list[float], duration_sec: float) -> tuple[list[float], list[float]]:
    orig_n: int = len(signal)
    if orig_n == 0 or duration_sec <= 0:
        return [], []

    fs: float = orig_n / duration_sec

    mean_val: float = sum(signal) / orig_n
    signal_ac: list[float] = [val - mean_val for val in signal]

    windowed: list[float]
    if orig_n > 1:
        windowed = [
            signal_ac[i] * (0.5 * (1.0 - _cos(TWO_PI * i / (orig_n - 1))))
            for i in range(orig_n)
        ]
    else:
        windowed = signal_ac

    acf: float = 2.0

    padded_n: int = _next_power_of_2(orig_n)
    padded_signal: list[float] = windowed + [0.0] * (padded_n - orig_n)
    padded_complex: list[complex] = [complex(v, 0.0) for v in padded_signal]

    fft_complex: list[complex] = _fft_recursive(padded_complex)

    half_n: int = padded_n // 2
    freqs: list[float] = []
    amplitudes: list[float] = []

    for k in range(half_n + 1):
        freq: float = (k * fs) / padded_n
        c: complex = fft_complex[k]

        mag: float = _sqrt(c.real * c.real + c.imag * c.imag)

        amp: float = (2.0 * acf / orig_n) * mag
        if k == 0 or k == half_n:
            amp /= 2.0

        freqs.append(freq)
        amplitudes.append(amp)

    return freqs, amplitudes
