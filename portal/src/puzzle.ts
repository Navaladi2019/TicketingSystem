// The bot puzzle (api/portal.openapi.yaml): find `solution` so that SHA-256(puzzle + ":" + solution) starts with
// `bits` zero bits. SHA-256 is written out here because Web Crypto is asynchronous: a promise for each of some
// hundred thousand tries takes many seconds.

const K = new Uint32Array([
  0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4, 0xab1c5ed5, 0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174,
  0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc, 0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da, 0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7, 0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967,
  0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13, 0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85, 0xa2bfe8a1, 0xa81a664b, 0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070,
  0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3, 0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7, 0xc67178f2,
])

const IV = new Uint32Array([0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a, 0x510e527f, 0x9b05688c, 0x1f83d9ab, 0x5be0cd19])
const W = new Uint32Array(64)

/** Adds the 64-byte block at `at` to the hash state `h`. No allocation: the solver runs this some hundred thousand times. */
function compress(h: Uint32Array, block: DataView, at: number) {
  for (let i = 0; i < 16; i++) W[i] = block.getUint32(at + i * 4)
  for (let i = 16; i < 64; i++) {
    const x = W[i - 15]!
    const y = W[i - 2]!
    W[i] = W[i - 16]! + (((x >>> 7) | (x << 25)) ^ ((x >>> 18) | (x << 14)) ^ (x >>> 3)) + W[i - 7]! + (((y >>> 17) | (y << 15)) ^ ((y >>> 19) | (y << 13)) ^ (y >>> 10))
  }
  let a = h[0]! | 0
  let b = h[1]! | 0
  let c = h[2]! | 0
  let d = h[3]! | 0
  let e = h[4]! | 0
  let f = h[5]! | 0
  let g = h[6]! | 0
  let j = h[7]! | 0
  for (let n = 0; n < 64; n++) {
    const t1 = (j + (((e >>> 6) | (e << 26)) ^ ((e >>> 11) | (e << 21)) ^ ((e >>> 25) | (e << 7))) + ((e & f) ^ (~e & g)) + K[n]! + W[n]!) | 0
    const t2 = ((((a >>> 2) | (a << 30)) ^ ((a >>> 13) | (a << 19)) ^ ((a >>> 22) | (a << 10))) + ((a & b) ^ (a & c) ^ (b & c))) | 0
    j = g
    g = f
    f = e
    e = (d + t1) | 0
    d = c
    c = b
    b = a
    a = (t1 + t2) | 0
  }
  h[0] = h[0]! + a
  h[1] = h[1]! + b
  h[2] = h[2]! + c
  h[3] = h[3]! + d
  h[4] = h[4]! + e
  h[5] = h[5]! + f
  h[6] = h[6]! + g
  h[7] = h[7]! + j
}

export function sha256(data: Uint8Array): Uint8Array {
  const length = (((data.length + 8) >> 6) + 1) << 6
  const block = new Uint8Array(length)
  block.set(data)
  block[data.length] = 0x80
  const view = new DataView(block.buffer)
  view.setUint32(length - 4, data.length * 8)
  const h = IV.slice()
  for (let start = 0; start < length; start += 64) compress(h, view, start)
  const out = new Uint8Array(32)
  const result = new DataView(out.buffer)
  h.forEach((v, n) => result.setUint32(n * 4, v))
  return out
}

function zeroBits(h: Uint32Array): number {
  let n = 0
  for (let i = 0; i < 8; i++) {
    if (h[i] !== 0) return n + Math.clz32(h[i]!)
    n += 32
  }
  return n
}

export function solve(puzzle: string, bits: number): string {
  const prefix = new TextEncoder().encode(`${puzzle}:`)
  // The whole blocks of the prefix never change: hash them once.
  const whole = prefix.length & ~63
  const start = IV.slice()
  const prefixView = new DataView(prefix.buffer)
  for (let at = 0; at < whole; at += 64) compress(start, prefixView, at)
  // What is left of it, the solution (ASCII) and the padding: two blocks at most, reused for every try.
  const rest = prefix.length - whole
  const tail = new Uint8Array(128)
  tail.set(prefix.subarray(whole))
  const view = new DataView(tail.buffer)
  const h = new Uint32Array(8)
  for (let n = 0; ; n++) {
    const solution = n.toString(36)
    const end = rest + solution.length
    for (let i = 0; i < solution.length; i++) tail[rest + i] = solution.charCodeAt(i)
    tail[end] = 0x80
    const size = end + 9 <= 64 ? 64 : 128
    tail.fill(0, end + 1, size)
    view.setUint32(size - 4, (whole + end) * 8)
    h.set(start)
    compress(h, view, 0)
    if (size === 128) compress(h, view, 64)
    if (zeroBits(h) >= bits) return solution
  }
}
