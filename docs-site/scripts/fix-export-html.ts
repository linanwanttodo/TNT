import fs from "fs";
import path from "path";

const outDir = path.join(process.cwd(), "out");

function htmlFiles(dir: string): string[] {
  if (!fs.existsSync(dir)) return [];
  const files: string[] = [];
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) files.push(...htmlFiles(full));
    else if (entry.name.endsWith(".html")) files.push(full);
  }
  return files;
}

let changed = 0;
for (const file of htmlFiles(outDir)) {
  const rel = path.relative(outDir, file);
  const isZhongwen = rel === "zh.html" || rel.startsWith(`zh${path.sep}`);
  if (!isZhongwen) continue;
  const html = fs.readFileSync(file, "utf8");
  const next = html.replace('<html lang="en"', '<html lang="zh-CN"');
  if (next !== html) {
    fs.writeFileSync(file, next);
    changed += 1;
  }
}

console.log(`docs export: marked ${changed} Chinese page(s) with lang="zh-CN"`);
