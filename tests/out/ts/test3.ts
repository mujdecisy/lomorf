export const PI: number = 3.141592653589793;
export const TWO_PI: number = 6.283185307179586;

export function _cos(x: number): number {
  x = _pyMod(x, TWO_PI);
  if ((x > PI)) {
    x -= TWO_PI;
  }
  let term: number = 1.0;
  let total: number = 1.0;
  let x2: number = (x * x);
  for (let i = 1; i < 10; i++) {
    term *= (-x2 / (((2 * i) - 1) * (2 * i)));
    total += term;
  }
  return total;
}

export function _sin(x: number): number {
  return _cos((x - (PI / 2.0)));
}

export function _sqrt(x: number): number {
  if ((x <= 0.0)) {
    return 0.0;
  }
  let guess: number = x;
  for (let _i1 = 0; _i1 < 25; _i1++) {
    guess = (0.5 * (guess + (x / guess)));
  }
  return guess;
}

export function _next_power_of_2(n: number): number {
  if ((n === 0)) {
    return 1;
  }
  return (2 ** _bitLength((n - 1)));
}

export function _take_strided(x: Complex[], start: number, step: number): Complex[] {
  let out: Complex[] = [];
  let i: number = start;
  while ((i < x.length)) {
    out.push(x[i]);
    i += step;
  }
  return out;
}

export function _fft_recursive(x: Complex[]): Complex[] {
  let n: number = x.length;
  if ((n <= 1)) {
    return x;
  }
  let even: Complex[] = _fft_recursive(_take_strided(x, 0, 2));
  let odd: Complex[] = _fft_recursive(_take_strided(x, 1, 2));
  let combined: Complex[] = _listRepeat([_complex(0, 0)], n);
  let half_n: number = Math.floor(n / 2);
  for (let k = 0; k < half_n; k++) {
    let angle: number = ((-TWO_PI * k) / n);
    let twiddle: Complex = _cMul(_complex(_cos(angle), _sin(angle)), odd[k]);
    combined[k] = _cAdd(even[k], twiddle);
    combined[(k + half_n)] = _cSub(even[k], twiddle);
  }
  return combined;
}

export function compute_fft_zero_import(signal: number[], duration_sec: number): [number[], number[]] {
  let orig_n: number = signal.length;
  if (((orig_n === 0) || (duration_sec <= 0))) {
    return [[], []];
  }
  let fs: number = (orig_n / duration_sec);
  let mean_val: number = (_sum(signal) / orig_n);
  let signal_ac: number[] = (() => { const _res: number[] = []; for (const val of signal) { _res.push((val - mean_val)); } return _res; })();
  let windowed: number[];
  if ((orig_n > 1)) {
    windowed = (() => { const _res: number[] = []; for (const i of _range(orig_n)) { _res.push((signal_ac[i] * (0.5 * (1.0 - _cos(((TWO_PI * i) / (orig_n - 1))))))); } return _res; })();
  } else {
    windowed = signal_ac;
  }
  let acf: number = 2.0;
  let padded_n: number = _next_power_of_2(orig_n);
  let padded_signal: number[] = [...windowed, ..._listRepeat([0.0], (padded_n - orig_n))];
  let padded_complex: Complex[] = (() => { const _res: Complex[] = []; for (const v of padded_signal) { _res.push(_complex(v, 0.0)); } return _res; })();
  let fft_complex: Complex[] = _fft_recursive(padded_complex);
  let half_n: number = Math.floor(padded_n / 2);
  let freqs: number[] = [];
  let amplitudes: number[] = [];
  for (let k = 0; k < (half_n + 1); k++) {
    let freq: number = ((k * fs) / padded_n);
    let c: Complex = fft_complex[k];
    let mag: number = _sqrt(((c.real * c.real) + (c.imag * c.imag)));
    let amp: number = (((2.0 * acf) / orig_n) * mag);
    if (((k === 0) || (k === half_n))) {
      amp /= 2.0;
    }
    freqs.push(freq);
    amplitudes.push(amp);
  }
  return [freqs, amplitudes];
}

function _range(...args: number[]): number[] {
  let start = 0;
  let stop = 0;
  let step = 1;
  if (args.length === 1) {
    stop = args[0];
  } else if (args.length === 2) {
    start = args[0];
    stop = args[1];
  } else if (args.length === 3) {
    start = args[0];
    stop = args[1];
    step = args[2];
  }
  const res: number[] = [];
  if (step > 0) {
    for (let i = start; i < stop; i += step) {
      res.push(i);
    }
  } else if (step < 0) {
    for (let i = start; i > stop; i += step) {
      res.push(i);
    }
  }
  return res;
}

export interface Complex {
  real: number;
  imag: number;
}

function _complex(real: number, imag: number): Complex {
  return { real, imag };
}

function _cAdd(a: Complex, b: Complex): Complex {
  return { real: a.real + b.real, imag: a.imag + b.imag };
}

function _cSub(a: Complex, b: Complex): Complex {
  return { real: a.real - b.real, imag: a.imag - b.imag };
}

function _cMul(a: Complex, b: Complex): Complex {
  return {
    real: a.real * b.real - a.imag * b.imag,
    imag: a.real * b.imag + a.imag * b.real,
  };
}

function _cDiv(a: Complex, b: Complex): Complex {
  const denom = b.real * b.real + b.imag * b.imag;
  return {
    real: (a.real * b.real + a.imag * b.imag) / denom,
    imag: (a.imag * b.real - a.real * b.imag) / denom,
  };
}

function _pyMod(a: number, b: number): number {
  const r = a % b;
  return (r < 0 && b > 0) || (r > 0 && b < 0) ? r + b : r;
}

function _bitLength(n: number): number {
  const v = Math.abs(Math.trunc(n));
  return v === 0 ? 0 : v.toString(2).length;
}

function _listRepeat<T>(items: T[], n: number): T[] {
  const res: T[] = [];
  for (let i = 0; i < n; i++) {
    res.push(...items);
  }
  return res;
}

function _sum(items: Iterable<number>): number {
  let total = 0;
  for (const v of items) {
    total += v;
  }
  return total;
}
