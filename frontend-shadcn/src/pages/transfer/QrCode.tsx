import { useMemo } from 'react';

const VERSION = 4;
const SIZE = VERSION * 4 + 17;
const DATA_CODEWORDS = 80;
const ECC_CODEWORDS = 20;
const MASK_PATTERN = 0;
const FORMAT_ECL_LOW = 1;

type Module = boolean | null;

type QrCodeProps = {
  value: string;
  title?: string;
  className?: string;
};

export function QrCode({ value, title, className }: QrCodeProps) {
  const matrix = useMemo(() => createQrMatrix(value), [value]);
  const path = useMemo(() => matrixToPath(matrix), [matrix]);
  const quietZone = 4;
  const viewBoxSize = matrix.length + quietZone * 2;

  return (
    <svg
      viewBox={`0 0 ${viewBoxSize} ${viewBoxSize}`}
      role="img"
      aria-label={title ?? value}
      shapeRendering="crispEdges"
      className={className}
    >
      {title && <title>{title}</title>}
      <rect width={viewBoxSize} height={viewBoxSize} fill="white" />
      <path d={path} fill="currentColor" transform={`translate(${quietZone} ${quietZone})`} />
    </svg>
  );
}

function createQrMatrix(value: string): boolean[][] {
  const bytes = Array.from(new TextEncoder().encode(value));
  const data = encodeDataCodewords(bytes);
  const ecc = reedSolomonRemainder(data, reedSolomonDivisor(ECC_CODEWORDS));
  const codewords = data.concat(ecc);

  const matrix = makeMatrix<Module>(null);
  const isFunction = makeMatrix(false);
  drawFunctionPatterns(matrix, isFunction);
  drawCodewords(matrix, isFunction, codewords);
  return matrix.map((row) => row.map(Boolean));
}

function encodeDataCodewords(bytes: number[]): number[] {
  const bits: number[] = [];
  appendBits(bits, 0x4, 4);
  appendBits(bits, bytes.length, 8);
  for (const byte of bytes) appendBits(bits, byte, 8);

  const capacityBits = DATA_CODEWORDS * 8;
  if (bits.length > capacityBits) {
    throw new Error('QR payload too long');
  }
  appendBits(bits, 0, Math.min(4, capacityBits - bits.length));
  while (bits.length % 8 !== 0) bits.push(0);

  const data: number[] = [];
  for (let i = 0; i < bits.length; i += 8) {
    let value = 0;
    for (let j = 0; j < 8; j += 1) value = (value << 1) | bits[i + j];
    data.push(value);
  }
  for (let pad = 0xec; data.length < DATA_CODEWORDS; pad ^= 0xec ^ 0x11) {
    data.push(pad);
  }
  return data;
}

function drawFunctionPatterns(matrix: Module[][], isFunction: boolean[][]) {
  drawFinder(matrix, isFunction, 3, 3);
  drawFinder(matrix, isFunction, SIZE - 4, 3);
  drawFinder(matrix, isFunction, 3, SIZE - 4);
  drawAlignment(matrix, isFunction, 26, 26);

  for (let i = 0; i < SIZE; i += 1) {
    if (!isFunction[6][i]) setFunctionModule(matrix, isFunction, i, 6, i % 2 === 0);
    if (!isFunction[i][6]) setFunctionModule(matrix, isFunction, 6, i, i % 2 === 0);
  }

  drawFormatBits(matrix, isFunction);
  setFunctionModule(matrix, isFunction, 8, VERSION * 4 + 9, true);
}

function drawFinder(matrix: Module[][], isFunction: boolean[][], centerX: number, centerY: number) {
  for (let y = -4; y <= 4; y += 1) {
    for (let x = -4; x <= 4; x += 1) {
      const xx = centerX + x;
      const yy = centerY + y;
      if (xx < 0 || xx >= SIZE || yy < 0 || yy >= SIZE) continue;
      const distance = Math.max(Math.abs(x), Math.abs(y));
      setFunctionModule(matrix, isFunction, xx, yy, distance !== 2 && distance !== 4);
    }
  }
}

function drawAlignment(matrix: Module[][], isFunction: boolean[][], centerX: number, centerY: number) {
  for (let y = -2; y <= 2; y += 1) {
    for (let x = -2; x <= 2; x += 1) {
      const distance = Math.max(Math.abs(x), Math.abs(y));
      setFunctionModule(matrix, isFunction, centerX + x, centerY + y, distance !== 1);
    }
  }
}

function drawFormatBits(matrix: Module[][], isFunction: boolean[][]) {
  const bits = formatBits(FORMAT_ECL_LOW, MASK_PATTERN);
  for (let i = 0; i <= 5; i += 1) setFunctionModule(matrix, isFunction, 8, i, bitAt(bits, i));
  setFunctionModule(matrix, isFunction, 8, 7, bitAt(bits, 6));
  setFunctionModule(matrix, isFunction, 8, 8, bitAt(bits, 7));
  setFunctionModule(matrix, isFunction, 7, 8, bitAt(bits, 8));
  for (let i = 9; i < 15; i += 1) setFunctionModule(matrix, isFunction, 14 - i, 8, bitAt(bits, i));

  for (let i = 0; i < 8; i += 1) setFunctionModule(matrix, isFunction, SIZE - 1 - i, 8, bitAt(bits, i));
  for (let i = 8; i < 15; i += 1) setFunctionModule(matrix, isFunction, 8, SIZE - 15 + i, bitAt(bits, i));
}

function drawCodewords(matrix: Module[][], isFunction: boolean[][], codewords: number[]) {
  let bitIndex = 0;
  const totalBits = codewords.length * 8;

  for (let right = SIZE - 1; right >= 1; right -= 2) {
    if (right === 6) right = 5;
    for (let vert = 0; vert < SIZE; vert += 1) {
      for (let j = 0; j < 2; j += 1) {
        const x = right - j;
        const upward = ((right + 1) & 2) === 0;
        const y = upward ? SIZE - 1 - vert : vert;
        if (isFunction[y][x]) continue;

        let dark = false;
        if (bitIndex < totalBits) {
          dark = bitAt(codewords[bitIndex >>> 3], 7 - (bitIndex & 7));
          bitIndex += 1;
        }
        if ((x + y) % 2 === 0) dark = !dark;
        matrix[y][x] = dark;
      }
    }
  }
}

function reedSolomonDivisor(degree: number): number[] {
  const result = new Array(degree).fill(0);
  result[degree - 1] = 1;
  let root = 1;
  for (let i = 0; i < degree; i += 1) {
    for (let j = 0; j < result.length; j += 1) {
      result[j] = gfMultiply(result[j], root);
      if (j + 1 < result.length) {
        result[j] ^= result[j + 1];
      }
    }
    root = gfMultiply(root, 0x02);
  }
  return result;
}

function reedSolomonRemainder(data: number[], divisor: number[]): number[] {
  const result = new Array(divisor.length).fill(0);
  for (const byte of data) {
    const factor = byte ^ result.shift();
    result.push(0);
    for (let i = 0; i < result.length; i += 1) {
      result[i] ^= gfMultiply(divisor[i], factor);
    }
  }
  return result;
}

function gfMultiply(x: number, y: number): number {
  let z = 0;
  for (let i = 7; i >= 0; i -= 1) {
    z = (z << 1) ^ ((z >>> 7) * 0x11d);
    z ^= ((y >>> i) & 1) * x;
  }
  return z & 0xff;
}

function formatBits(ecl: number, mask: number): number {
  const data = (ecl << 3) | mask;
  let rem = data;
  for (let i = 0; i < 10; i += 1) rem = (rem << 1) ^ (((rem >>> 9) & 1) * 0x537);
  return ((data << 10) | rem) ^ 0x5412;
}

function matrixToPath(matrix: boolean[][]): string {
  const parts: string[] = [];
  for (let y = 0; y < matrix.length; y += 1) {
    for (let x = 0; x < matrix.length; x += 1) {
      if (matrix[y][x]) parts.push(`M${x},${y}h1v1h-1z`);
    }
  }
  return parts.join('');
}

function appendBits(bits: number[], value: number, length: number) {
  for (let i = length - 1; i >= 0; i -= 1) bits.push((value >>> i) & 1);
}

function bitAt(value: number, index: number): boolean {
  return ((value >>> index) & 1) !== 0;
}

function setFunctionModule(matrix: Module[][], isFunction: boolean[][], x: number, y: number, dark: boolean) {
  matrix[y][x] = dark;
  isFunction[y][x] = true;
}

function makeMatrix<T>(value: T): T[][] {
  return Array.from({ length: SIZE }, () => Array.from({ length: SIZE }, () => value));
}
