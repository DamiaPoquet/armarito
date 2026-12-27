// Zero-dependency 1D barcode decoder (EAN-13, UPC-A, EAN-8, UPC-E, Code 128 A/B/C)
// Used as a fallback when the browser does not implement the native BarcodeDetector API
// (such as iOS Safari / WebKit and Firefox).

// EAN/UPC digit module widths (4 runs summing to 7 modules).
// Left L-codes are S-B-S-B; Right R-codes share the exact same widths as B-S-B-S.
const EAN_L = [
  [3, 2, 1, 1], // 0
  [2, 2, 2, 1], // 1
  [2, 1, 2, 2], // 2
  [1, 4, 1, 1], // 3
  [1, 1, 3, 2], // 4
  [1, 2, 3, 1], // 5
  [1, 1, 1, 4], // 6
  [1, 3, 1, 2], // 7
  [1, 2, 1, 3], // 8
  [3, 1, 1, 2], // 9
];

// Left G-codes (even parity) are the exact reverse of L-codes.
const EAN_G = EAN_L.map((p) => [p[3], p[2], p[1], p[0]]);
const EAN_LG = [...EAN_L, ...EAN_G];

// EAN-13 first-digit parity bitmask (bit 5..0: 0 = L, 1 = G for left digits 1..6).
const EAN13_PARITY = [
  0b000000, // 0 (also UPC-A)
  0b001011, // 1
  0b001101, // 2
  0b001110, // 3
  0b010011, // 4
  0b011001, // 5
  0b011100, // 6
  0b010101, // 7
  0b010110, // 8
  0b011010, // 9
];

// UPC-E parity bitmasks for number system 0 (indices 0..9) and number system 1 (indices 10..19).
// Bit 5..0: 0 = L (odd), 1 = G (even).
const UPCE_PARITY = [
  0b111000, 0b110100, 0b110010, 0b110001, 0b101100,
  0b100110, 0b100011, 0b101010, 0b101001, 0b100101,
  0b000111, 0b001011, 0b001101, 0b001110, 0b010011,
  0b011001, 0b011100, 0b010101, 0b010110, 0b011010,
];

// ISO/IEC 15417 Code 128 patterns (0..105: 6 runs summing to 11; 106 STOP: 7 runs summing to 13).
const CODE128_STRINGS = [
  '212222', '222122', '222221', '121223', '121322', '131222', '122213', '122312', '132212', '221213',
  '221312', '231212', '112232', '122132', '122231', '113222', '123122', '123221', '223211', '221132',
  '221231', '213212', '223112', '312131', '311222', '321122', '321221', '312212', '322112', '322211',
  '212123', '212321', '232121', '111323', '131123', '131321', '112313', '132113', '132311', '211313',
  '231113', '231311', '112133', '112331', '132131', '113123', '113321', '133121', '313121', '211331',
  '231131', '213113', '213311', '213131', '311123', '311321', '331121', '312113', '312311', '332111',
  '314111', '221411', '431111', '111224', '111422', '121124', '121421', '141122', '141221', '112214',
  '112412', '122114', '122411', '142112', '142211', '241211', '221114', '413111', '241112', '134111',
  '111242', '121142', '121241', '114212', '124112', '124211', '411212', '421112', '421211', '212141',
  '214121', '412121', '111143', '111341', '131141', '114113', '114311', '411113', '411311', '113141',
  '114131', '311141', '411131', '211412', '211214', '211232', '2331112',
];
const CODE128_PATTERNS = CODE128_STRINGS.map((s) => Array.from(s, (c) => c.charCodeAt(0) - 48));
const CODE128_STOP = CODE128_PATTERNS[106];

// Normalized L1 pattern matching variance (ZXing-style).
// Returns Infinity when any single run deviates past maxIndividual.
function patternVariance(runs, offset, pattern, maxIndividual) {
  const len = pattern.length;
  let total = 0;
  let patternLen = 0;
  for (let i = 0; i < len; i++) {
    total += runs[offset + i];
    patternLen += pattern[i];
  }
  if (total < patternLen) return Infinity;
  const unit = total / patternLen;
  const maxInd = maxIndividual * unit;
  let totalVar = 0;
  for (let i = 0; i < len; i++) {
    const diff = Math.abs(runs[offset + i] - pattern[i] * unit);
    if (diff > maxInd) return Infinity;
    totalVar += diff;
  }
  return totalVar / total;
}

function sumRuns(runs, start, count) {
  let s = 0;
  for (let i = 0; i < count; i++) s += runs[start + i];
  return s;
}

// Combined similar-edge (T-distance) + normalized variance matcher for EAN/UPC digits.
// Similar-edge distances (r0+r1, r1+r2, r2+r3) cancel uniform bar blooming/shrinkage on phone cameras.
function matchEANDigit(runs, offset, patterns, expectedUnit) {
  const r0 = runs[offset];
  const r1 = runs[offset + 1];
  const r2 = runs[offset + 2];
  const r3 = runs[offset + 3];
  const total = r0 + r1 + r2 + r3;
  if (total < 6) return -1;
  if (expectedUnit > 0 && (total < expectedUnit * 5.2 || total > expectedUnit * 8.8)) return -1;
  const unit = total / 7;
  const t1 = (r0 + r1) / unit;
  const t2 = (r1 + r2) / unit;
  const t3 = (r2 + r3) / unit;

  let bestIdx = -1;
  let bestScore = 0.52;
  for (let i = 0; i < patterns.length; i++) {
    const p = patterns[i];
    const v = patternVariance(runs, offset, p, 0.88);
    if (v === Infinity) continue;
    const eErr = (Math.abs(t1 - (p[0] + p[1])) + Math.abs(t2 - (p[1] + p[2])) + Math.abs(t3 - (p[2] + p[3]))) / 7;
    if (eErr > 0.32) continue;
    const score = v * 0.35 + eErr * 0.65;
    if (score < bestScore) {
      bestScore = score;
      bestIdx = i;
    }
  }
  return bestIdx;
}

function validEANChecksum(digits) {
  const n = digits.length;
  let sum = 0;
  for (let i = n - 2, odd = true; i >= 0; i--, odd = !odd) {
    sum += digits[i] * (odd ? 3 : 1);
  }
  return (10 - (sum % 10)) % 10 === digits[n - 1];
}

function expandUPCE(ns, d, check) {
  let body;
  const last = d[5];
  if (last === 0 || last === 1 || last === 2) {
    body = `${d[0]}${d[1]}${last}0000${d[2]}${d[3]}${d[4]}`;
  } else if (last === 3) {
    body = `${d[0]}${d[1]}${d[2]}00000${d[3]}${d[4]}`;
  } else if (last === 4) {
    body = `${d[0]}${d[1]}${d[2]}${d[3]}00000${d[4]}`;
  } else {
    body = `${d[0]}${d[1]}${d[2]}${d[3]}${d[4]}0000${last}`;
  }
  return `${ns}${body}${check}`;
}

const GUARD_3 = [1, 1, 1];
const GUARD_5 = [1, 1, 1, 1, 1];
const UPCE_END = [1, 1, 1, 1, 1, 1];

// Try decoding EAN-13 (including UPC-A), EAN-8, or UPC-E from alternating run lengths.
// firstIsDark indicates whether runs[0] is a dark (black) bar.
function decodeEANFromRuns(runs, firstIsDark) {
  const n = runs.length;
  const startOffset = firstIsDark ? 0 : 1;

  for (let i = startOffset; i + 32 < n; i += 2) {
    if (i === 0) continue; // Require white quiet zone before start guard.
    if (patternVariance(runs, i, GUARD_3, 0.85) > 0.48) continue;
    const startW = runs[i] + runs[i + 1] + runs[i + 2];
    const startUnit = startW / 3;
    if (startUnit < 1.2 || runs[i - 1] < startUnit * 2.5) continue;

    // 1. Try EAN-13 (59 runs / 95 modules from i..i+58)
    if (i + 58 < n) {
      const mid = i + 27;
      const end = i + 56;
      const totalW = sumRuns(runs, i, 59);
      const unit = totalW / 95;
      const midW = sumRuns(runs, mid, 5);
      const endW = sumRuns(runs, end, 3);
      if (
        unit >= 1.2 &&
        startW >= unit * 2.1 && startW <= unit * 4.2 &&
        midW >= unit * 3.5 && midW <= unit * 6.5 &&
        endW >= unit * 2.1 && endW <= unit * 4.2 &&
        patternVariance(runs, mid, GUARD_5, 0.85) <= 0.50 &&
        patternVariance(runs, end, GUARD_3, 0.85) <= 0.50 &&
        runs[i - 1] >= unit * 3.0 &&
        (end + 3 >= n || runs[end + 3] >= unit * 3.0)
      ) {
        const digits = new Array(13);
        let parity = 0;
        let ok = true;
        for (let d = 0; d < 6; d++) {
          const idx = matchEANDigit(runs, i + 3 + d * 4, EAN_LG, unit);
          if (idx < 0) { ok = false; break; }
          digits[d + 1] = idx % 10;
          parity = (parity << 1) | (idx >= 10 ? 1 : 0);
        }
        if (ok) {
          const firstDigit = EAN13_PARITY.indexOf(parity);
          if (firstDigit >= 0) {
            digits[0] = firstDigit;
            for (let d = 0; d < 6; d++) {
              const idx = matchEANDigit(runs, mid + 5 + d * 4, EAN_L, unit);
              if (idx < 0) { ok = false; break; }
              digits[7 + d] = idx;
            }
            if (ok && validEANChecksum(digits)) {
              return { rawValue: digits.join(''), format: 'ean_13' };
            }
          }
        }
      }
    }

    // 2. Try EAN-8 (43 runs / 67 modules from i..i+42)
    if (i + 42 < n) {
      const mid = i + 19;
      const end = i + 40;
      const totalW = sumRuns(runs, i, 43);
      const unit = totalW / 67;
      const midW = sumRuns(runs, mid, 5);
      const endW = sumRuns(runs, end, 3);
      if (
        unit >= 1.2 &&
        startW >= unit * 2.1 && startW <= unit * 4.2 &&
        midW >= unit * 3.5 && midW <= unit * 6.5 &&
        endW >= unit * 2.1 && endW <= unit * 4.2 &&
        patternVariance(runs, mid, GUARD_5, 0.85) <= 0.50 &&
        patternVariance(runs, end, GUARD_3, 0.85) <= 0.50 &&
        runs[i - 1] >= unit * 3.0 &&
        (end + 3 >= n || runs[end + 3] >= unit * 3.0)
      ) {
        const digits = new Array(8);
        let ok = true;
        for (let d = 0; d < 4; d++) {
          const idx = matchEANDigit(runs, i + 3 + d * 4, EAN_L, unit);
          if (idx < 0) { ok = false; break; }
          digits[d] = idx;
        }
        if (ok) {
          for (let d = 0; d < 4; d++) {
            const idx = matchEANDigit(runs, mid + 5 + d * 4, EAN_L, unit);
            if (idx < 0) { ok = false; break; }
            digits[4 + d] = idx;
          }
          if (ok && validEANChecksum(digits)) {
            return { rawValue: digits.join(''), format: 'ean_8' };
          }
        }
      }
    }

    // 3. Try UPC-E (33 runs / 51 modules from i..i+32)
    if (i + 32 < n) {
      const end = i + 27;
      const totalW = sumRuns(runs, i, 33);
      const unit = totalW / 51;
      const endW = sumRuns(runs, end, 6);
      if (
        unit >= 1.4 &&
        startW >= unit * 2.1 && startW <= unit * 4.2 &&
        endW >= unit * 4.2 && endW <= unit * 7.8 &&
        patternVariance(runs, end, UPCE_END, 0.85) <= 0.45 &&
        runs[i - 1] >= unit * 3.5 &&
        (end + 6 >= n || runs[end + 6] >= unit * 3.5)
      ) {
        const middle = new Array(6);
        let parity = 0;
        let ok = true;
        for (let d = 0; d < 6; d++) {
          const idx = matchEANDigit(runs, i + 3 + d * 4, EAN_LG, unit);
          if (idx < 0) { ok = false; break; }
          middle[d] = idx % 10;
          parity = (parity << 1) | (idx >= 10 ? 1 : 0);
        }
        if (ok) {
          const pIdx = UPCE_PARITY.indexOf(parity);
          if (pIdx >= 0) {
            const ns = pIdx >= 10 ? 1 : 0;
            const check = pIdx % 10;
            const expanded = expandUPCE(ns, middle, check);
            const digits12 = Array.from(expanded, (c) => c.charCodeAt(0) - 48);
            if (validEANChecksum(digits12)) {
              return { rawValue: `${ns}${middle.join('')}${check}`, format: 'upc_e' };
            }
          }
        }
      }
    }
  }
  return null;
}

function matchCode128Symbol(runs, offset, expectedUnit) {
  const r0 = runs[offset];
  const r1 = runs[offset + 1];
  const r2 = runs[offset + 2];
  const r3 = runs[offset + 3];
  const r4 = runs[offset + 4];
  const r5 = runs[offset + 5];
  const total = r0 + r1 + r2 + r3 + r4 + r5;
  if (total < 10) return -1;
  if (expectedUnit > 0 && (total < expectedUnit * 8.2 || total > expectedUnit * 13.8)) return -1;
  const unit = total / 11;
  const t1 = (r0 + r1) / unit;
  const t2 = (r1 + r2) / unit;
  const t3 = (r2 + r3) / unit;
  const t4 = (r3 + r4) / unit;
  const t5 = (r4 + r5) / unit;

  let bestCode = -1;
  let bestScore = 0.34;
  for (let code = 0; code < 106; code++) {
    const p = CODE128_PATTERNS[code];
    const v = patternVariance(runs, offset, p, 0.8);
    if (v === Infinity) continue;
    const eErr = (
      Math.abs(t1 - (p[0] + p[1])) +
      Math.abs(t2 - (p[1] + p[2])) +
      Math.abs(t3 - (p[2] + p[3])) +
      Math.abs(t4 - (p[3] + p[4])) +
      Math.abs(t5 - (p[4] + p[5]))
    ) / 11;
    const score = v * 0.4 + eErr * 0.6;
    if (score < bestScore) {
      bestScore = score;
      bestCode = code;
    }
  }
  return bestCode;
}

// Try decoding Code 128 (A, B, or C) with strict ISO/IEC 15417 Mod-103 checksum validation.
function decodeCode128FromRuns(runs, firstIsDark) {
  const n = runs.length;
  const startOffset = firstIsDark ? 0 : 1;

  for (let i = startOffset; i + 18 < n; i += 2) {
    if (i === 0) continue;
    let startCode = -1;
    let bestStartVar = 0.26;
    for (let sc = 103; sc <= 105; sc++) {
      const v = patternVariance(runs, i, CODE128_PATTERNS[sc], 0.65);
      if (v < bestStartVar) {
        bestStartVar = v;
        startCode = sc;
      }
    }
    if (startCode < 0) continue;

    let startWidth = 0;
    for (let k = 0; k < 6; k++) startWidth += runs[i + k];
    const unit = startWidth / 11;
    if (unit < 1.2 || runs[i - 1] < unit * 4.2) continue;

    const symbols = [startCode];
    let pos = i + 6;
    let stopped = false;

    while (pos + 6 <= n && symbols.length < 96) {
      // Check for 7-run STOP symbol (106)
      if (pos + 7 <= n && patternVariance(runs, pos, CODE128_STOP, 0.72) <= 0.30) {
        const stopW = sumRuns(runs, pos, 7);
        if (stopW >= unit * 9.5 && stopW <= unit * 16.5 && (pos + 7 >= n || runs[pos + 7] >= unit * 4.2)) {
          stopped = true;
        }
        break;
      }
      const sym = matchCode128Symbol(runs, pos, unit);
      if (sym < 0 || sym >= 103) break;
      symbols.push(sym);
      pos += 6;
    }

    if (!stopped || symbols.length < 3) continue; // need start + >=1 data + checksum

    const checkSym = symbols[symbols.length - 1];
    let weighted = symbols[0];
    for (let idx = 1; idx < symbols.length - 1; idx++) {
      weighted += symbols[idx] * idx;
    }
    if (weighted % 103 !== checkSym) continue;

    // Convert Code 128 symbols to ASCII text.
    let mode = startCode === 103 ? 'A' : startCode === 104 ? 'B' : 'C';
    let shiftOnce = false;
    let out = '';
    for (let idx = 1; idx < symbols.length - 1; idx++) {
      const sym = symbols[idx];
      if (mode === 'C') {
        if (sym < 100) {
          out += sym < 10 ? `0${sym}` : `${sym}`;
        } else if (sym === 100) {
          mode = 'B';
        } else if (sym === 101) {
          mode = 'A';
        }
        continue;
      }
      if (sym === 99) { mode = 'C'; shiftOnce = false; continue; }
      if (sym === 100 && mode === 'A') { mode = 'B'; shiftOnce = false; continue; }
      if (sym === 101 && mode === 'B') { mode = 'A'; shiftOnce = false; continue; }
      if (sym === 98) { shiftOnce = true; continue; }
      if (sym >= 95) continue; // FNC / control codes

      const active = shiftOnce ? (mode === 'A' ? 'B' : 'A') : mode;
      shiftOnce = false;
      if (active === 'B') {
        out += String.fromCharCode(sym + 32);
      } else {
        out += sym < 64 ? String.fromCharCode(sym + 32) : String.fromCharCode(sym - 64);
      }
    }

    if (out.length > 0) {
      return { rawValue: out, format: 'code_128' };
    }
  }
  return null;
}

// Compute O(N) sliding-window local min and max using monotonic deques.
// Local midpoint (min + max)/2 stays centered between ink and paper even next to bright quiet zones.
function computeLocalMinMax(luma, len, halfWin, minOut, maxOut, minQ, maxQ) {
  let minHead = 0, minTail = 0;
  let maxHead = 0, maxTail = 0;
  let right = 0;

  for (let i = 0; i < len; i++) {
    const hi = i + halfWin < len ? i + halfWin : len - 1;
    while (right <= hi) {
      const v = luma[right];
      while (minTail > minHead && luma[minQ[minTail - 1]] >= v) minTail--;
      minQ[minTail++] = right;
      while (maxTail > maxHead && luma[maxQ[maxTail - 1]] <= v) maxTail--;
      maxQ[maxTail++] = right;
      right++;
    }
    const lo = i > halfWin ? i - halfWin : 0;
    if (minQ[minHead] < lo) minHead++;
    if (maxQ[maxHead] < lo) maxHead++;
    minOut[i] = luma[minQ[minHead]];
    maxOut[i] = luma[maxQ[maxHead]];
  }
}

// Convert a 1D luminance array into alternating dark/light run lengths using local midpoint thresholding.
function binarizeToRuns(luma, len, minBuf, maxBuf, runsBuf, bias) {
  let runCount = 0;
  let currentDark = false;
  let currentLen = 0;
  let firstIsDark = false;

  for (let i = 0; i < len; i++) {
    const lo = minBuf[i];
    const hi = maxBuf[i];
    const isDark = (hi - lo >= 20) && (luma[i] < ((lo + hi) * 0.5) - bias);

    if (i === 0) {
      firstIsDark = isDark;
      currentDark = isDark;
      currentLen = 1;
    } else if (isDark === currentDark) {
      currentLen++;
    } else {
      runsBuf[runCount++] = currentLen;
      currentDark = isDark;
      currentLen = 1;
    }
  }
  if (currentLen > 0) runsBuf[runCount++] = currentLen;
  return { count: runCount, firstIsDark };
}

function decodeScanline(luma, len, work, formatsSet) {
  const tryEAN = !formatsSet || formatsSet.has('ean_13') || formatsSet.has('ean_8') || formatsSet.has('upc_a') || formatsSet.has('upc_e');
  const try128 = !formatsSet || formatsSet.has('code_128');

  const halfWin = Math.max(20, Math.min(64, (len / 12) | 0));
  computeLocalMinMax(luma, len, halfWin, work.minBuf, work.maxBuf, work.minQ, work.maxQ);

  for (const bias of [0, 12, -12]) {
    const { count, firstIsDark } = binarizeToRuns(luma, len, work.minBuf, work.maxBuf, work.runsBuf, bias);
    if (count < 24) continue;
    const runs = work.runsBuf.subarray(0, count);

    if (tryEAN) {
      const hit = decodeEANFromRuns(runs, firstIsDark);
      if (hit) return hit;
    }
    if (try128) {
      const hit = decodeCode128FromRuns(runs, firstIsDark);
      if (hit) return hit;
    }

    // Reverse scanline so upside-down (180-degree rotated) barcodes decode cleanly.
    for (let k = 0; k < count; k++) work.revBuf[k] = runs[count - 1 - k];
    const revRuns = work.revBuf.subarray(0, count);
    const revFirstDark = (count & 1) === 1 ? firstIsDark : !firstIsDark;
    if (tryEAN) {
      const hit = decodeEANFromRuns(revRuns, revFirstDark);
      if (hit) return hit;
    }
    if (try128) {
      const hit = decodeCode128FromRuns(revRuns, revFirstDark);
      if (hit) return hit;
    }
  }
  return null;
}

// Extract a 3-row-averaged horizontal scanline (reduces camera sensor grain without blurring vertical bars).
function sampleHorizontal(rgba, width, height, y, out) {
  const y0 = Math.max(0, y - 1);
  const y2 = Math.min(height - 1, y + 1);
  const row0 = y0 * width * 4;
  const row1 = y * width * 4;
  const row2 = y2 * width * 4;
  for (let x = 0, p = 0; x < width; x++, p += 4) {
    const l0 = (rgba[row0 + p] * 77 + rgba[row0 + p + 1] * 150 + rgba[row0 + p + 2] * 29) >> 8;
    const l1 = (rgba[row1 + p] * 77 + rgba[row1 + p + 1] * 150 + rgba[row1 + p + 2] * 29) >> 8;
    const l2 = (rgba[row2 + p] * 77 + rgba[row2 + p + 1] * 150 + rgba[row2 + p + 2] * 29) >> 8;
    out[x] = (l0 + l1 * 2 + l2) >> 2;
  }
}

// Extract a 3-column-averaged vertical scanline (handles rotated bottles/boxes).
function sampleVertical(rgba, width, height, x, out) {
  const x0 = Math.max(0, x - 1) * 4;
  const x1 = x * 4;
  const x2 = Math.min(width - 1, x + 1) * 4;
  const stride = width * 4;
  for (let y = 0, row = 0; y < height; y++, row += stride) {
    const l0 = (rgba[row + x0] * 77 + rgba[row + x0 + 1] * 150 + rgba[row + x0 + 2] * 29) >> 8;
    const l1 = (rgba[row + x1] * 77 + rgba[row + x1 + 1] * 150 + rgba[row + x1 + 2] * 29) >> 8;
    const l2 = (rgba[row + x2] * 77 + rgba[row + x2 + 1] * 150 + rgba[row + x2 + 2] * 29) >> 8;
    out[y] = (l0 + l1 * 2 + l2) >> 2;
  }
}

// Center-out scanline fractions so codes centered on the viewfinder laser decode first.
const H_FRACTIONS = [0.5, 0.44, 0.56, 0.37, 0.63, 0.3, 0.7, 0.22, 0.78];
const V_FRACTIONS = [0.5, 0.4, 0.6, 0.3, 0.7];

function createScratch(maxLen) {
  return {
    maxLen,
    luma: new Uint8Array(maxLen),
    minBuf: new Uint8Array(maxLen),
    maxBuf: new Uint8Array(maxLen),
    minQ: new Int32Array(maxLen),
    maxQ: new Int32Array(maxLen),
    runsBuf: new Int32Array(maxLen),
    revBuf: new Int32Array(maxLen),
  };
}

// Decode 1D barcodes from an ImageData buffer ({ data, width, height }).
// Returns { rawValue, format, hits } or null.
export function decodeBarcodeFromImageData(imageData, formatsSet = null, scratch = null) {
  const { data: rgba, width, height } = imageData;
  if (!rgba || width < 64 || height < 24) return null;

  const maxLen = Math.max(width, height);
  const work = scratch && scratch.maxLen >= maxLen ? scratch : createScratch(maxLen);

  const tally = new Map();
  let best = null;

  const record = (hit) => {
    const entry = tally.get(hit.rawValue) || { ...hit, hits: 0 };
    entry.hits++;
    tally.set(hit.rawValue, entry);
    if (!best || entry.hits > best.hits) best = entry;
    return entry.hits >= 2;
  };

  for (const f of H_FRACTIONS) {
    const y = Math.floor(height * f);
    sampleHorizontal(rgba, width, height, y, work.luma);
    const hit = decodeScanline(work.luma, width, work, formatsSet);
    if (hit && record(hit)) return best;
  }

  for (const f of V_FRACTIONS) {
    const x = Math.floor(width * f);
    sampleVertical(rgba, width, height, x, work.luma);
    const hit = decodeScanline(work.luma, height, work, formatsSet);
    if (hit && record(hit)) return best;
  }

  return best;
}

function yieldToMain() {
  if (typeof globalThis.scheduler?.yield === 'function') {
    return globalThis.scheduler.yield();
  }
  return new Promise((resolve) => setTimeout(resolve, 0));
}

// Drop-in BarcodeDetector-compatible fallback using <canvas> + pure-JS 1D decoding.
export class FallbackBarcodeDetector {
  constructor({ formats } = {}) {
    this._formats = Array.isArray(formats) && formats.length ? new Set(formats) : null;
    this._canvas = null;
    this._ctx = null;
    this._scratch = null;
    this._pendingCode = '';
    this._pendingTs = 0;
  }

  static getSupportedFormats() {
    return Promise.resolve(['ean_13', 'ean_8', 'upc_a', 'upc_e', 'code_128']);
  }

  async detect(source) {
    const srcW = source?.videoWidth || source?.naturalWidth || source?.width || 0;
    const srcH = source?.videoHeight || source?.naturalHeight || source?.height || 0;
    if (!srcW || !srcH) return [];

    // Cap working width to 960px for crisp ~6-10px modules without slow 4K canvas readbacks.
    const scale = srcW > 960 ? 960 / srcW : 1;
    const w = Math.max(64, Math.round(srcW * scale));
    const h = Math.max(24, Math.round(srcH * scale));

    if (!this._canvas) {
      this._canvas = document.createElement('canvas');
      this._ctx = this._canvas.getContext('2d', { willReadFrequently: true });
    }
    if (this._canvas.width !== w || this._canvas.height !== h) {
      this._canvas.width = w;
      this._canvas.height = h;
    }
    const maxLen = Math.max(w, h);
    if (!this._scratch || this._scratch.maxLen < maxLen) {
      this._scratch = createScratch(maxLen);
    }

    const startMs = performance.now();
    this._ctx.drawImage(source, 0, 0, w, h);
    const img = this._ctx.getImageData(0, 0, w, h);

    // Yield before decoding if frame readback took long on a busy device.
    if (performance.now() - startMs >= 35) await yieldToMain();

    const hit = decodeBarcodeFromImageData(img, this._formats, this._scratch);
    if (!hit) return [];

    // Require 2 agreeing scanlines in the same frame OR 2 confirming frames within 900ms
    // so noisy camera frames cannot trigger false positives.
    const now = Date.now();
    if (hit.hits >= 2 || (hit.rawValue === this._pendingCode && now - this._pendingTs < 900)) {
      this._pendingCode = '';
      this._pendingTs = 0;
      return [{ rawValue: hit.rawValue, format: hit.format }];
    }
    this._pendingCode = hit.rawValue;
    this._pendingTs = now;
    return [];
  }
}
