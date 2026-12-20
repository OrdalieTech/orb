// A small highlighter for code blocks: keywords, strings, comments and called names, the three
// syntax colours plus faint comments. It only colours; the text and what copy takes stay as sent.

const KEYWORDS = {
  go: "break case chan const continue default defer else fallthrough for func go goto if import interface map package range return select struct switch type var true false nil iota bool byte error int int8 int16 int32 int64 uint uint8 uint16 uint32 uint64 uintptr float32 float64 string rune any",
  js: "async await break case catch class const continue debugger default delete do else export extends false finally for from function if import in instanceof let new null of return static super switch this throw true try typeof undefined var void while with yield",
  ts: "abstract as declare enum implements interface keyof namespace private protected public readonly type unknown never any string number boolean",
  py: "and as assert async await break class continue def del elif else except False finally for from global if import in is lambda None nonlocal not or pass raise return True try while with yield self",
  rs: "as async await break const continue crate dyn else enum extern false fn for if impl in let loop match mod move mut pub ref return self Self static struct super trait true type unsafe use where while i8 i16 i32 i64 u8 u16 u32 u64 usize isize f32 f64 bool str String Vec Option Result Some None Ok Err",
  sh: "if then else elif fi for in do done while until case esac function return local export echo exit set unset source",
  sql: "select from where and or not insert into values update set delete create table index concurrently on drop alter add primary key references join left right inner outer group by order having limit offset as distinct null is in exists between like case when then else end begin commit rollback",
  c: "auto break case char const continue default do double else enum extern float for goto if inline int long register return short signed sizeof static struct switch typedef union unsigned void volatile while class namespace public private protected template typename virtual override new delete this true false nullptr bool",
  java: "abstract boolean break byte case catch char class const continue default do double else enum extends final finally float for if implements import instanceof int interface long new null package private protected public return short static super switch this throw throws true false try void while fun val var when object data sealed override suspend let guard func struct protocol extension self nil",
};

const ALIAS = {
  golang: "go", javascript: "js", jsx: "js", mjs: "js", cjs: "js", svelte: "js", typescript: "ts", tsx: "ts",
  python: "py", rust: "rs", bash: "sh", shell: "sh", zsh: "sh", console: "sh", psql: "sql", postgres: "sql",
  cpp: "c", "c++": "c", h: "c", hpp: "c", cs: "c", csharp: "c", kotlin: "java", kt: "java", swift: "java", scala: "java",
};

const sets = new Map();
function words(lang) {
  if (!sets.has(lang)) {
    const list = KEYWORDS[lang] + (lang === "ts" ? ` ${KEYWORDS.js}` : "");
    sets.set(lang, new Set(lang === "sql" ? list.split(" ").flatMap(w => [w, w.toUpperCase()]) : list.split(" ")));
  }
  return sets.get(lang);
}

export function syntaxLang(lang) {
  const l = String(lang || "").toLowerCase().trim();
  const k = ALIAS[l] || l;
  return KEYWORDS[k] ? k : "";
}

// Past this size a block is left plain: colouring is a nicety, never a cost.
const LIMIT = 20_000;

// highlight splits code into runs of { t, c }: c is "kw", "str", "fn", "com" or "".
export function highlight(code, lang) {
  const text = String(code || "");
  const l = syntaxLang(lang);
  if (!l || text.length > LIMIT) return [{ t: text, c: "" }];
  const kw = words(l);
  const hashComments = l === "py" || l === "sh";
  const dashComments = l === "sql";
  const out = [];
  let plain = "";
  const push = (t, c) => {
    if (!c) { plain += t; return; }
    if (plain) { out.push({ t: plain, c: "" }); plain = ""; }
    out.push({ t, c });
  };
  let i = 0;
  while (i < text.length) {
    const ch = text[i];
    const rest = text.slice(i, i + 2);
    // Comments
    if ((!hashComments && !dashComments && rest === "//") || (hashComments && ch === "#" && (l !== "sh" || i === 0 || /\s/.test(text[i - 1]))) || (dashComments && rest === "--")) {
      const end = text.indexOf("\n", i);
      const stop = end < 0 ? text.length : end;
      push(text.slice(i, stop), "com");
      i = stop;
      continue;
    }
    if (rest === "/*" && !hashComments) {
      const end = text.indexOf("*/", i + 2);
      const stop = end < 0 ? text.length : end + 2;
      push(text.slice(i, stop), "com");
      i = stop;
      continue;
    }
    // Strings: quotes and Go's and JS's backticks, ended on their line except backticks.
    if (ch === '"' || ch === "'" || ch === "`") {
      let j = i + 1;
      while (j < text.length && text[j] !== ch && (ch === "`" || text[j] !== "\n")) j += text[j] === "\\" ? 2 : 1;
      const stop = Math.min(text.length, j + 1);
      push(text.slice(i, stop), "str");
      i = stop;
      continue;
    }
    // Words: keywords, or names called right after.
    if (/[A-Za-z_$]/.test(ch)) {
      let j = i + 1;
      while (j < text.length && /[\w$]/.test(text[j])) j++;
      const w = text.slice(i, j);
      if (kw.has(w)) push(w, "kw");
      else if (text[j] === "(" && !/^[A-Z][A-Z0-9_]*$/.test(w)) push(w, "fn");
      else push(w, "");
      i = j;
      continue;
    }
    push(ch, "");
    i++;
  }
  if (plain) out.push({ t: plain, c: "" });
  return out;
}
