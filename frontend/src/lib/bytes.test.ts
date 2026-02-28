import { describe, expect, it } from "vitest";
import { decode, encode, formatJSONText, preferred } from "./bytes";
describe("binary transport representations", () => {
  it("round trips every byte and the maximum payload size", () => {
    for (const data of [
      new Uint8Array(),
      Uint8Array.from({ length: 256 }, (_, i) => i),
      new Uint8Array(1048576).fill(255),
    ])
      for (const encoding of ["hex", "base64"] as const)
        expect(decode(encode(data, encoding), encoding)).toEqual(data);
  });
  it("preserves BOM, NUL, astral characters, and Unicode", () => {
    for (const text of ["", "\ufeffhello", "a\0b", "你好 🦊"])
      expect(encode(decode(text, "text"), "text")).toBe(text);
  });
  it("rejects lossy or malformed representations", () => {
    expect(() => encode(new Uint8Array([255]), "text")).toThrow();
    for (const text of ["\ud800", "\udc00"])
      expect(() => decode(text, "text")).toThrow();
    for (const text of ["a", "gg", "aa bb"])
      expect(() => decode(text, "hex")).toThrow();
    for (const text of ["/x==", "AA", "AA==\n", "-_=="])
      expect(() => decode(text, "base64")).toThrow();
    expect(() => decode("{", "json")).toThrow();
  });
  it("classifies binary without replacing bytes", () => {
    expect(preferred(new Uint8Array([255, 0]))).toBe("hex");
    expect(preferred(decode('{"ok":true}', "text"))).toBe("json");
  });
  it("formats JSON without changing numeric tokens or string escapes", () => {
    const text =
      '{"n":9007199254740993,"d":1.2300,"e":1e100,"s":"a\\\"b","a":[{},[],true,null]}';
    const output = formatJSONText(text);
    expect(output).toContain("9007199254740993");
    expect(output).toContain("1.2300");
    expect(output).toContain("1e100");
    expect(JSON.parse(output)).toEqual(JSON.parse(text));
  });
});
