/* Shared pure byte conversions. No UTF-8 replacement or implicit JSON rewrite. */
(function (root) {
  "use strict";
  const textEncoder = new TextEncoder();
  const textDecoder = new TextDecoder("utf-8", {
    fatal: true,
    ignoreBOM: true,
  });
  function decode(data, encoding) {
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
  function encode(bytes, encoding) {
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
  function preferred(bytes) {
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
  function preview(bytes) {
    try {
      const text = encode(bytes, "text");
      if (!/[\u0000-\u001f\u007f]/.test(text)) return text;
    } catch {
      /* binary */
    }
    return "hex:" + encode(bytes, "hex");
  }
  const api = { decode, encode, preferred, preview };
  if (typeof module !== "undefined" && module.exports) module.exports = api;
  else root.EmberCodec = api;
})(globalThis);
