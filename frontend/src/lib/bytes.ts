export type Encoding = "text" | "json" | "hex" | "base64";
const textEncoder = new TextEncoder();
const textDecoder = new TextDecoder("utf-8", {
  fatal: true,
  ignoreBOM: true,
});
export function decode(data: string, encoding: Encoding): Uint8Array {
  if (encoding === "text" || encoding === "json") {
    // TextEncoder replaces lone surrogates; reject rather than silently change.
    for (let i = 0; i < data.length; i++) {
      const c = data.charCodeAt(i);
      if (c >= 0xd800 && c <= 0xdbff) {
        const next = data.charCodeAt(++i);
        if (!(next >= 0xdc00 && next <= 0xdfff))
          throw new Error(
            "Text contains an unpaired Unicode surrogate. Use hex or base64 for binary bytes.",
          );
      } else if (c >= 0xdc00 && c <= 0xdfff)
        throw new Error("Text contains an unpaired Unicode surrogate.");
    }
    if (encoding === "json") JSON.parse(data);
    return textEncoder.encode(data);
  }
  if (encoding === "hex") {
    if (!/^(?:[\da-f]{2})*$/i.test(data))
      throw new Error(
        "Hex requires pairs of hexadecimal digits, without spaces.",
      );
    return Uint8Array.from(data.match(/../g) || [], (b) => parseInt(b, 16));
  }
  if (encoding === "base64") {
    if (
      !/^(?:[A-Za-z0-9+/]{4})*(?:[A-Za-z0-9+/]{2}==|[A-Za-z0-9+/]{3}=)?$/.test(
        data,
      )
    )
      throw new Error("Use standard padded base64, without whitespace.");
    const raw = atob(data);
    if (btoa(raw) !== data)
      throw new Error("Base64 has noncanonical padding bits.");
    return Uint8Array.from(raw, (c) => c.charCodeAt(0));
  }
  throw new Error("Unknown encoding.");
}
export function encode(bytes: Uint8Array, encoding: Encoding): string {
  if (encoding === "hex")
    return Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("");
  if (encoding === "base64") {
    let raw = "";
    for (let i = 0; i < bytes.length; i += 8192)
      raw += String.fromCharCode(...bytes.subarray(i, i + 8192));
    return btoa(raw);
  }
  const text = textDecoder.decode(bytes);
  if (encoding === "json") JSON.parse(text);
  else if (encoding !== "text") throw new Error("Unknown encoding.");
  return text;
}
export function preferred(bytes: Uint8Array): Encoding {
  try {
    const text = encode(bytes, "text");
    if (/[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f]/.test(text))
      return "hex";
    try {
      JSON.parse(text);
      return "json";
    } catch {
      return "text";
    }
  } catch {
    return "hex";
  }
}
export function preview(bytes: Uint8Array): string {
  try {
    const text = encode(bytes, "text");
    if (!/[\u0000-\u001f\u007f]/.test(text)) return text;
  } catch {
    /* binary */
  }
  return "hex:" + encode(bytes, "hex");
}

export function formatJSONText(text: string): string {
  JSON.parse(text);
  let out = "",
    indent = 0,
    inString = false,
    escaped = false;
  for (let i = 0; i < text.length; i++) {
    const c = text[i];
    if (inString) {
      out += c;
      if (escaped) escaped = false;
      else if (c === "\\") escaped = true;
      else if (c === '"') inString = false;
      continue;
    }
    if (c === '"') {
      inString = true;
      out += c;
    } else if (/\s/.test(c)) continue;
    else if (c === "{" || c === "[") {
      out += c;
      indent++;
      if (text.slice(i + 1).trimStart()[0] !== (c === "{" ? "}" : "]"))
        out += "\n" + "  ".repeat(indent);
    } else if (c === "}" || c === "]") {
      indent--;
      if (!/[{[]$/.test(out)) out += "\n" + "  ".repeat(indent);
      out += c;
    } else if (c === ",") out += ",\n" + "  ".repeat(indent);
    else if (c === ":") out += ": ";
    else out += c;
  }
  return out;
}
export function keyLabel(base64: string): string {
  const b = decode(base64, "base64");
  return preview(b.subarray(0, 96)) + (b.length > 96 ? "…" : "");
}
