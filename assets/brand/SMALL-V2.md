# Nefos Hub  (swarm-console) — small-size v2

日付: 2026-12-07 (JST)  
担当: そら  
対象: 16 / 24 / 32 / 48 / 64px のピクセルスナップ（フラットタイル）＋ macOS icns

## なぜ直したか

handoff / 現行パックの 16px（とやや 32px）は、1024 からの縮小やライト付きフレームのままだった。リングが中間グレーになって、グリフが沈み、タイルのグラデが濁り、ダークなタブバー（#202124）にタイルのフチが溶けていた。

## ルール（<=64px）

- タイルはフラット `#1c1c1a`（グラデ / プリズム / 影なし）
- リングとグリフは `#f5f5f4` を不透明のまま
- リングは 16px で 1px、32px で 2px（24=2、48=3、64=3）、ピクセルグリッドにスナップ
- 角は 23.5% の円弧角丸。16px はきれいなコーナーピクセルで近似
- タイルのフチに 1px の明るいエッジ（`#1c1c1a` + 白 18% ≒ `#454543`）でダーク UI から分離
- グリフはリングに重ねない。24px 以上は 1px の隙間を確保
- 64px は 48px の拡大ではなく、同じルールで描き直したもの（icns の `icon_32x32@2x` 用）

128 / 256 / 512 / 1024 は既存のライト付き 1024 マスター（またはその縮小）のまま。

## ファイル

- `nefos-hub-16.png` `nefos-hub-24.png` `nefos-hub-32.png` `nefos-hub-48.png` `nefos-hub-64.png` — v2
- `nefos-hub-128.png` `nefos-hub-256.png` `nefos-hub-512.png` `nefos-hub-1024.png` — 現行（ライトあり）のコピー
- `icon.ico` / `nefos-hub.ico` — 16 / 24 / 32 / 48 / 64（v2） / 256（ライトあり）
- `favicon.ico` — 16 / 32 / 48（v2）
- `favicon-16.png` `favicon-32.png`
- `iconset/` — macOS iconset（下記）
- `icon.icns` / `nefos-hub.icns` — 同じ中身。icnsutil で検証済み
- `check-sheet.png` — 現行 vs v2、実寸と 8x、地は `#f5f5f4` / `#202124` / `#0e0e0e`。フッターに 24 / 48 / 64 と icns の対応表

### icns / iconset の対応（Apple グリッド、2026-12-07）

キャンバスは透明。タイルは 824/1024 で中央（1024 では余白 100px）。

- `icon_16x16.png` = 16 キャンバス、v2 フラット 14px タイル（余白 1px、影なし）
- `icon_16x16@2x.png` / `icon_32x32.png` = 32 キャンバス、v2 フラット 26px タイル（余白 3px）
- `icon_32x32@2x.png` = 64 キャンバス、v2 フラット 52px タイル（余白 6px）
- `icon_128x128.png` 以降 = ライト付き 1024 マスターをタイルに縮小＋ソフトシャドウ
- `icon_512x512@2x.png` = `macos-appicon-1024.png` と同一

フルブリードの以前の icns は `icon-fullbleed-prev.icns`。ico / favicon / Linux PNG 16–64 / `nefos-hub-1024.png` はフルブリードのまま変えていない。確認シートは `check-sheet-icns-grid.png`。

GitHub への書き込み・PR・Issue はこのパックの範囲外。差し込みは担当の子 → かな経由。
