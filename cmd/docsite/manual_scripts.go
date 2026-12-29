package main

import (
	"os"
	"path/filepath"
)

const (
	themeScriptFile  = "theme.js"
	manualScriptFile = "manual.js"
)

// themeScript loads synchronously in <head> so the saved theme applies before first paint.
const themeScript = `try{var t=localStorage.getItem("theme");if(t==="light"||t==="dark")document.documentElement.dataset.theme=t;}catch(e){}
`

const manualScript = movedSectionScript + `(function () {
  const controlKeywords = new Set(["if","else","while","for","return","break","continue","match","case","try","catch","finally","throw","yield","await","in","by","as","instanceof"]);
  const declarationKeywords = new Set(["func","class","interface","enum","module","import","export","let","const","type","async","static","extends","implements"]);
  const constants = new Set(["true","false","null","this","super"]);
  const primitiveTypes = new Set(["int","float","decimal","string","bool","bytes","void","any","auto","callable","generator","iterable"]);
  const operators = new Set(["++","--","==","!=","<=",">=","&&","||","?.","??","..","..<","=>","+=","-=","*=","/=","//=","%=","**=","&=","|=","^=","<<=",">>=","**","//","<<",">>","+","-","*","/","%","<",">","!","=","&","|","^","~","?",":",".",",",";","(",")","[","]","{","}","@"]);

  function esc(text) {
    return text.replace(/[&<>"']/g, function (ch) {
      return {"&":"&amp;","<":"&lt;",">":"&gt;","\"":"&quot;","'":"&#39;"}[ch];
    });
  }
  function span(cls, text) {
    return '<span class="' + cls + '">' + esc(text) + '</span>';
  }
  function isAlpha(ch) {
    return /[A-Za-z_]/.test(ch);
  }
  function isIdent(ch) {
    return /[A-Za-z0-9_]/.test(ch);
  }
  function readString(src, i, quote) {
    let j = i + 1;
    while (j < src.length) {
      if (src[j] === "\\") {
        j += 2;
        continue;
      }
      if (src[j] === quote) {
        j++;
        break;
      }
      j++;
    }
    return j;
  }
  function readTripleString(src, i, quote) {
    const marker = quote + quote + quote;
    const end = src.indexOf(marker, i + 3);
    return end < 0 ? src.length : end + 3;
  }
  function readNumber(src, i) {
    let j = i;
    if (src.slice(i, i + 2).match(/^0[xX]/)) {
      j += 2;
      while (j < src.length && /[0-9A-Fa-f_]/.test(src[j])) j++;
      return j;
    }
    if (src.slice(i, i + 2).match(/^0[bB]/)) {
      j += 2;
      while (j < src.length && /[01_]/.test(src[j])) j++;
      return j;
    }
    if (src.slice(i, i + 2).match(/^0[oO]/)) {
      j += 2;
      while (j < src.length && /[0-7_]/.test(src[j])) j++;
      return j;
    }
    while (j < src.length && /[0-9_]/.test(src[j])) j++;
    if (src[j] === "." && src[j + 1] !== "." && /[0-9]/.test(src[j + 1] || "")) {
      j++;
      while (j < src.length && /[0-9_]/.test(src[j])) j++;
    }
    if (/[eE]/.test(src[j] || "")) {
      let k = j + 1;
      if (/[+-]/.test(src[k] || "")) k++;
      if (/[0-9]/.test(src[k] || "")) {
        j = k + 1;
        while (j < src.length && /[0-9_]/.test(src[j])) j++;
      }
    }
    if (/[fF]/.test(src[j] || "")) j++;
    return j;
  }
  function readOperator(src, i) {
    for (let len = 3; len >= 1; len--) {
      const op = src.slice(i, i + len);
      if (operators.has(op)) return i + len;
    }
    return i + 1;
  }
  function highlightGeblang(src) {
    let out = "";
    let i = 0;
    while (i < src.length) {
      const ch = src[i];
      if (ch === "#") {
        const j = src.indexOf("\n", i);
        const end = j < 0 ? src.length : j;
        out += span("hl-comment", src.slice(i, end));
        i = end;
        continue;
      }
      if (src.slice(i, i + 2) === "/*") {
        const end = src.indexOf("*/", i + 2);
        const j = end < 0 ? src.length : end + 2;
        out += span("hl-comment", src.slice(i, j));
        i = j;
        continue;
      }
      if ((ch === '"' || ch === "'") && src.slice(i, i + 3) === ch + ch + ch) {
        const j = readTripleString(src, i, ch);
        out += span("hl-string", src.slice(i, j));
        i = j;
        continue;
      }
      if (ch === '"' || ch === "'") {
        const j = readString(src, i, ch);
        out += span("hl-string", src.slice(i, j));
        i = j;
        continue;
      }
      if (/[0-9]/.test(ch)) {
        const j = readNumber(src, i);
        out += span("hl-number", src.slice(i, j));
        i = j;
        continue;
      }
      if (ch === "@" && isAlpha(src[i + 1] || "")) {
        let j = i + 1;
        while (j < src.length && isIdent(src[j])) j++;
        out += span("hl-decorator", src.slice(i, j));
        i = j;
        continue;
      }
      if (isAlpha(ch)) {
        let j = i + 1;
        while (j < src.length && isIdent(src[j])) j++;
        const word = src.slice(i, j);
        let k = j;
        while (k < src.length && /\s/.test(src[k])) k++;
        if (controlKeywords.has(word)) out += span("hl-keyword", word);
        else if (declarationKeywords.has(word)) out += span("hl-declaration", word);
        else if (constants.has(word)) out += span("hl-constant", word);
        else if (primitiveTypes.has(word) || /^[A-Z]/.test(word)) out += span("hl-type", word);
        else if (src[k] === "(") out += span("hl-function", word);
        else out += esc(word);
        i = j;
        continue;
      }
      if (operators.has(ch) || "+-*/%=!<>&|^~?:.,;()[]{}".includes(ch)) {
        const j = readOperator(src, i);
        out += span("hl-operator", src.slice(i, j));
        i = j;
        continue;
      }
      out += esc(ch);
      i++;
    }
    return out;
  }
  document.querySelectorAll("pre code.language-gb, pre code.language-geblang").forEach(function (block) {
    block.innerHTML = highlightGeblang(block.textContent);
  });
  function copyText(text) {
    if (navigator.clipboard && navigator.clipboard.writeText) {
      return navigator.clipboard.writeText(text);
    }
    return new Promise(function (resolve, reject) {
      var area = document.createElement("textarea");
      area.value = text;
      area.setAttribute("readonly", "");
      area.style.position = "fixed";
      area.style.opacity = "0";
      document.body.appendChild(area);
      area.select();
      var ok = false;
      try { ok = document.execCommand("copy"); } catch (e) {}
      document.body.removeChild(area);
      ok ? resolve() : reject();
    });
  }
  document.querySelectorAll("pre > code").forEach(function (block) {
    var pre = block.parentNode;
    var wrap = document.createElement("div");
    wrap.className = "code-wrap";
    pre.parentNode.insertBefore(wrap, pre);
    wrap.appendChild(pre);
    var btn = document.createElement("button");
    btn.type = "button";
    btn.className = "copy-btn";
    btn.textContent = "copy";
    btn.setAttribute("aria-label", "Copy code to clipboard");
    btn.addEventListener("click", function () {
      copyText(block.textContent.replace(/\n$/, "")).then(function () {
        btn.textContent = "copied";
      }, function () {
        btn.textContent = "failed";
      }).then(function () {
        setTimeout(function () { btn.textContent = "copy"; }, 1200);
      });
    });
    wrap.appendChild(btn);
  });
  var toggle = document.querySelector(".theme-toggle");
  if (toggle) {
    toggle.addEventListener("click", function () {
      var root = document.documentElement;
      var current = root.dataset.theme || (matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light");
      var next = current === "dark" ? "light" : "dark";
      root.dataset.theme = next;
      try { localStorage.setItem("theme", next); } catch (e) {}
    });
  }
})();
`

func writeAssets(outDir string) error {
	for name, content := range map[string]string{
		manualCSSFile:    manualCSS + searchCSS,
		themeScriptFile:  themeScript,
		manualScriptFile: manualScript,
	} {
		if err := os.WriteFile(filepath.Join(outDir, name), []byte(content), 0o644); err != nil {
			return err
		}
	}
	return nil
}
