// Unit tests for the zero-dependency 1D barcode decoder (EAN-13, UPC-A, EAN-8, UPC-E, Code 128).
import assert from 'node:assert/strict';
import { decodeBarcodeFromImageData } from '../internal/web/static/js/barcode1d.js';

const EAN_L = [
  '0001101', '0011001', '0010011', '0111101', '0100011',
  '0110001', '0101111', '0111011', '0110111', '0001011',
];
const EAN_G = [
  '0100111', '0110011', '0011011', '0100001', '0011101',
  '0111001', '0000101', '0010001', '0001001', '0010111',
];
const EAN_R = EAN_L.map((s) => Array.from(s, (c) => (c === '1' ? '0' : '1')).join(''));
const EAN13_PARITY = ['LLLLLL', 'LLGLGG', 'LLGGLG', 'LLGGGL', 'LGLLGG', 'LGGLLG', 'LGGGLL', 'LGLGLG', 'LGLGGL', 'LGGLGL'];
const UPCE_PARITY_0 = ['GGGLLL', 'GGLGLL', 'GGLLGL', 'GGLLLG', 'GLGGLL', 'GLLGGL', 'GLLLGG', 'GLGLGL', 'GLGLLG', 'GLLGLG'];

const CODE128 = [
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

function encodeEAN13(code) {
  const digits = Array.from(code, Number);
  const parity = EAN13_PARITY[digits[0]];
  let bits = '0000000000' + '101';
  for (let i = 0; i < 6; i++) {
    bits += (parity[i] === 'L' ? EAN_L : EAN_G)[digits[i + 1]];
  }
  bits += '01010';
  for (let i = 0; i < 6; i++) {
    bits += EAN_R[digits[7 + i]];
  }
  bits += '101' + '0000000000';
  return bits;
}

function encodeEAN8(code) {
  const digits = Array.from(code, Number);
  let bits = '0000000000' + '101';
  for (let i = 0; i < 4; i++) bits += EAN_L[digits[i]];
  bits += '01010';
  for (let i = 0; i < 4; i++) bits += EAN_R[digits[4 + i]];
  bits += '101' + '0000000000';
  return bits;
}

function encodeUPCE(code8) {
  const digits = Array.from(code8, Number);
  assert.equal(digits[0], 0);
  const parity = UPCE_PARITY_0[digits[7]];
  let bits = '0000000000' + '101';
  for (let i = 0; i < 6; i++) {
    bits += (parity[i] === 'L' ? EAN_L : EAN_G)[digits[i + 1]];
  }
  bits += '010101' + '0000000000';
  return bits;
}

function encodeCode128B(text) {
  const syms = [104];
  let sum = 104;
  for (let i = 0; i < text.length; i++) {
    const val = text.charCodeAt(i) - 32;
    syms.push(val);
    sum += val * (i + 1);
  }
  syms.push(sum % 103, 106);
  let bits = '0'.repeat(12);
  for (const sym of syms) {
    const pat = CODE128[sym];
    for (let j = 0; j < pat.length; j++) {
      bits += (j % 2 === 0 ? '1' : '0').repeat(Number(pat[j]));
    }
  }
  bits += '0'.repeat(12);
  return bits;
}

function encodeCode128C(digitsEven) {
  const syms = [105];
  let sum = 105;
  for (let i = 0; i < digitsEven.length; i += 2) {
    const val = Number(digitsEven.slice(i, i + 2));
    syms.push(val);
    sum += val * (i / 2 + 1);
  }
  syms.push(sum % 103, 106);
  let bits = '0'.repeat(12);
  for (const sym of syms) {
    const pat = CODE128[sym];
    for (let j = 0; j < pat.length; j++) {
      bits += (j % 2 === 0 ? '1' : '0').repeat(Number(pat[j]));
    }
  }
  bits += '0'.repeat(12);
  return bits;
}

function renderBitsToImage(bits, {
  modulePx = 4,
  height = 120,
  vertical = false,
  reverse = false,
  gradient = false,
  blur = false,
  bloom = 0,
  noise = 0,
} = {}) {
  const src = reverse ? Array.from(bits).reverse().join('') : bits;
  const barLen = src.length * modulePx;
  const pad = 24;
  const len = barLen + pad * 2;
  const row = new Float32Array(len);

  for (let x = 0; x < len; x++) {
    const bx = x - pad;
    let isDark = false;
    if (bx >= 0 && bx < barLen) {
      const m = Math.floor(bx / modulePx);
      isDark = src[m] === '1';
      if (bloom > 0 && !isDark) {
        const sub = bx % modulePx;
        if ((sub < bloom && m > 0 && src[m - 1] === '1') || (sub >= modulePx - bloom && m + 1 < src.length && src[m + 1] === '1')) {
          isDark = true;
        }
      }
    }
    const baseWhite = gradient ? 110 + (x / len) * 140 : 242;
    const baseBlack = gradient ? 15 + (x / len) * 55 : 22;
    row[x] = isDark ? baseBlack : baseWhite;
  }

  if (blur) {
    const blurred = new Float32Array(len);
    for (let x = 0; x < len; x++) {
      const a = row[Math.max(0, x - 1)];
      const b = row[x];
      const c = row[Math.min(len - 1, x + 1)];
      blurred[x] = (a + b * 2 + c) / 4;
    }
    row.set(blurred);
  }

  const width = vertical ? height : len;
  const imgH = vertical ? len : height;
  const data = new Uint8ClampedArray(width * imgH * 4);
  let seed = 1337;
  const rand = () => {
    seed = (seed * 1664525 + 1013904223) >>> 0;
    return (seed / 0xffffffff) * 2 - 1;
  };

  for (let y = 0; y < imgH; y++) {
    for (let x = 0; x < width; x++) {
      const pos = vertical ? y : x;
      const v = Math.max(0, Math.min(255, Math.round(row[pos] + (noise ? rand() * noise : 0))));
      const p = (y * width + x) * 4;
      data[p] = v;
      data[p + 1] = v;
      data[p + 2] = v;
      data[p + 3] = 255;
    }
  }
  return { data, width, height: imgH };
}

// 1. EAN-13 (European + US UPC-A with leading 0)
for (const code of ['4006381333931', '8480000108357', '7394376616501', '0012345678905']) {
  const bits = encodeEAN13(code);
  const res = decodeBarcodeFromImageData(renderBitsToImage(bits));
  assert.equal(res?.rawValue, code, `EAN-13 upright failed for ${code}`);
  assert.equal(res?.format, 'ean_13');

  const rev = decodeBarcodeFromImageData(renderBitsToImage(bits, { reverse: true }));
  assert.equal(rev?.rawValue, code, `EAN-13 upside-down failed for ${code}`);

  const vert = decodeBarcodeFromImageData(renderBitsToImage(bits, { vertical: true }));
  assert.equal(vert?.rawValue, code, `EAN-13 vertical failed for ${code}`);

  const tough = decodeBarcodeFromImageData(renderBitsToImage(bits, {
    modulePx: 5, gradient: true, blur: true, bloom: 1, noise: 14,
  }));
  assert.equal(tough?.rawValue, code, `EAN-13 degraded lighting/blur/bloom failed for ${code}`);
}

// 2. EAN-8
for (const code of ['96385074', '55123457']) {
  const bits = encodeEAN8(code);
  assert.equal(decodeBarcodeFromImageData(renderBitsToImage(bits))?.rawValue, code);
  assert.equal(decodeBarcodeFromImageData(renderBitsToImage(bits, { reverse: true, gradient: true }))?.rawValue, code);
}

// 3. UPC-E
for (const code of ['04252614', '01234565']) {
  const bits = encodeUPCE(code);
  const res = decodeBarcodeFromImageData(renderBitsToImage(bits));
  assert.equal(res?.rawValue, code);
  assert.equal(res?.format, 'upc_e');
  assert.equal(decodeBarcodeFromImageData(renderBitsToImage(bits, { reverse: true }))?.rawValue, code);
}

// 4. Code 128B (including Armarito Grocycodes!) & Code 128C
for (const text of ['grcy:p:1', 'grcy:p:42:lot_abc123', 'grcy:r:7', 'ARMARITO-2026']) {
  const bits = encodeCode128B(text);
  const res = decodeBarcodeFromImageData(renderBitsToImage(bits, { modulePx: 3 }));
  assert.equal(res?.rawValue, text, `Code 128B upright failed for ${text}`);
  assert.equal(res?.format, 'code_128');

  const rev = decodeBarcodeFromImageData(renderBitsToImage(bits, { modulePx: 3, reverse: true, gradient: true, blur: true }));
  assert.equal(rev?.rawValue, text, `Code 128B upside-down degraded failed for ${text}`);
}
{
  const bits = encodeCode128C('841012800010');
  const res = decodeBarcodeFromImageData(renderBitsToImage(bits, { modulePx: 3 }));
  assert.equal(res?.rawValue, '841012800010');
  assert.equal(res?.format, 'code_128');
}

// 5. Corrupted checksum & random noise produce zero false positives
{
  // Flip check digit of 4006381333931 -> 4006381333932 (invalid!)
  const badBits = encodeEAN13('4006381333932');
  assert.equal(decodeBarcodeFromImageData(renderBitsToImage(badBits)), null, 'invalid EAN-13 checksum should be rejected');

  let seed = 42;
  const randByte = () => {
    seed = (seed * 1664525 + 1013904223) >>> 0;
    return (seed >>> 24) & 0xff;
  };
  for (let frame = 0; frame < 40; frame++) {
    const w = 320, h = 120;
    const data = new Uint8ClampedArray(w * h * 4);
    for (let i = 0; i < data.length; i += 4) {
      const v = randByte();
      data[i] = v; data[i + 1] = v; data[i + 2] = v; data[i + 3] = 255;
    }
    assert.equal(decodeBarcodeFromImageData({ data, width: w, height: h }), null, `noise frame ${frame} falsely decoded`);
  }
}

console.log('barcode1d tests passed');
