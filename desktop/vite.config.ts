import { readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { gzipSync } from "node:zlib";

import react from "@vitejs/plugin-react";
import { defineConfig, type Plugin } from "vite";

const outDir = fileURLToPath(new URL("./out/renderer", import.meta.url));

/** Betik ve stil ikiliye sıkıştırılmış gömülür, internal/packed açar (K-212). */
const packed: Plugin = {
  name: "packed-assets",
  closeBundle() {
    const dir = join(outDir, "assets");
    for (const name of readdirSync(dir).filter((n) => /\.(js|css)$/.test(n))) {
      writeFileSync(join(dir, `${name}.gz`), gzipSync(readFileSync(join(dir, name)), { level: 9 }));
      rmSync(join(dir, name));
    }
  },
};

// Arayüz paketlenmiş uygulamada file:// üzerinden loadFile ile açılıyor;
// bu yüzden yollar GÖRELİ (base: "./"). Geliştirmede de canlı sunucu yok:
// CSP'ye geliştirme istisnası açılmasın diye hep derlenmiş dosya yüklenir.
export default defineConfig({
  root: fileURLToPath(new URL("./src/renderer", import.meta.url)),
  publicDir: fileURLToPath(new URL("./public", import.meta.url)),
  base: "./",
  plugins: [react(), packed],
  build: {
    outDir,
    emptyOutDir: true,
    // Kaynak haritası ikiliye gömülmez: dağıtılan pakette işe yaramaz, ~1,4 MB.
    sourcemap: false,
    target: "esnext",
  },
});
