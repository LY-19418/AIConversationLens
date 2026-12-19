import { describe, expect, it } from 'vitest';
import { sha1Hex, textHashOf, utf8ByteLength } from '../../src/shared/hash';

describe('sha1 / 字节计数', () => {
  it('标准向量', () => {
    expect(sha1Hex('')).toBe('da39a3ee5e6b4b0d3255bfef95601890afd80709');
    expect(sha1Hex('abc')).toBe('a9993e364706816aba3e25717850c26c9cd0d89d');
    expect(sha1Hex('The quick brown fox jumps over the lazy dog')).toBe(
      '2fd4e1c67a2d28fced849ee1bb76e7391b93eb12',
    );
  });

  it('中文按 UTF-8 计字节', () => {
    expect(utf8ByteLength('abc')).toBe(3);
    expect(utf8ByteLength('中文')).toBe(6);
    expect(utf8ByteLength('😀')).toBe(4);
  });

  it('text_hash 只取前 200 字', () => {
    const long = 'a'.repeat(200) + 'b'.repeat(50);
    expect(textHashOf(long)).toBe(sha1Hex('a'.repeat(200)));
    expect(textHashOf(long)).not.toBe(sha1Hex(long));
  });
});
