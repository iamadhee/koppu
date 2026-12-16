// Makes sample files in a temporary folder and starts the real server on it.
import { spawn, spawnSync } from 'node:child_process';
import { createWriteStream, cpSync, mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

const port = process.env.E2E_PORT ?? '8099', auth = process.env.E2E_AUTH ?? 'none';
const d = mkdtempSync(join(tmpdir(), 'koppu-e2e-')), f = join(d, 'files');
mkdirSync(join(d, 'private'));
writeFileSync(join(d, 'private', 'secret.txt'), 'secret');
for (const p of ['Photos', 'Documents', 'Movies', 'Empty', 'Many', 'Work', 'data']) mkdirSync(p === 'data' ? join(d, p) : join(f, p), { recursive: true });
const ff = (...a) => auth === 'none' && spawnSync('ffmpeg', ['-v', 'error', '-y', ...a]);
for (let i = 1; i <= 24; i++) ff('-f', 'lavfi', '-i', `gradients=s=1600x1200:c0=0x${((i * 654321) % 0xffffff).toString(16).padStart(6, '0')}:c1=0x1b6a53:seed=${i}`, '-frames:v', '1', join(f, 'Photos', `IMG_${4200 + i}.jpg`));
ff('-f', 'lavfi', '-i', 'testsrc=d=20:s=1280x720:r=30', '-f', 'lavfi', '-i', 'sine=d=20', '-c:v', 'libx264', '-pix_fmt', 'yuv420p', '-movflags', '+faststart', join(f, 'Movies', 'Test film.mp4'));
ff('-f', 'lavfi', '-i', 'sine=frequency=300:d=30', join(f, 'Voice note.mp3'));
if (auth === 'none') {
  // VP9 and Opus play in all test browsers. H.264 does not.
  mkdirSync(join(f, 'Films'));
  const t = (s) => new Date(s * 1000).toISOString().slice(11, 19) + ',000';
  writeFileSync(join(f, 'Films', 'Coast.en.srt'), Array.from({ length: 50 }, (_, i) => `${i + 1}\n${t(i * 4)} --> ${t(i * 4 + 3)}\n${i % 2 ? `Line ${i}` : `<i>Slanted ${i}</i>`}\n`).join('\n'));
  writeFileSync(join(d, 'chapters'), ';FFMETADATA1\n' + [[0, 80, 'The harbour'], [80, 200, 'Low tide']].map(([a, b, n]) => `[CHAPTER]\nTIMEBASE=1/1\nSTART=${a}\nEND=${b}\ntitle=${n}\n`).join(''));
  ff('-f', 'lavfi', '-i', 'testsrc2=d=200:s=320x180:r=10', '-f', 'lavfi', '-i', 'sine=d=200:f=300', '-f', 'lavfi', '-i', 'sine=d=200:f=600', '-i', join(f, 'Films', 'Coast.en.srt'), '-i', join(d, 'chapters'),
    '-map', '0', '-map', '1', '-map', '2', '-map', '3', '-map_chapters', '4', '-c:v', 'libvpx-vp9', '-deadline', 'realtime', '-cpu-used', '8', '-g', '40', '-c:a', 'libopus', '-ac', '2', '-c:s', 'srt',
    '-metadata:s:a:0', 'language=tam', '-metadata:s:a:1', 'language=eng', '-metadata:s:s:0', 'language=eng', join(f, 'Films', 'Coast.mkv'));
  ff('-f', 'lavfi', '-i', 'testsrc2=d=12:s=320x180:r=10', '-f', 'lavfi', '-i', 'sine=d=12', '-c:v', 'libvpx-vp9', '-deadline', 'realtime', '-cpu-used', '8', '-c:a', 'libopus', join(f, 'Films', 'Delta.webm'));
  ff('-f', 'lavfi', '-i', 'testsrc2=d=30:s=320x240:r=10', '-f', 'lavfi', '-i', 'sine=d=30', '-c:v', 'mpeg4', '-c:a', 'mp3', join(f, 'Films', 'Old.avi'));
}
writeFileSync(join(f, 'Movies', 'old.avi'), 'not a film');
writeFileSync(join(f, 'Documents', 'Balcony garden.md'), '---\ntitle: x\n---\n# Balcony garden\n\nWater the **curry leaf** plant.\n\n- Mint\n\n![p](../Photos/IMG_4201.jpg)\n\n[code](main.go)\n\n<script>window.hacked=1</script><img src=x onerror="window.hacked=1">\n');
writeFileSync(join(f, 'Documents', 'main.go'), 'package main\n\nimport "fmt"\n\nfunc main() {\n\tfmt.Println("hello")\n}\n');
writeFileSync(join(f, 'Documents', 'big.log'), Array.from({ length: 60000 }, (_, i) => `line ${i} of a long log file`).join('\n'));
writeFileSync(join(f, 'evil.html'), '<script>window.parent.hacked=1;document.title="bad"</script>');
cpSync(join(import.meta.dirname, 'sample.pdf'), join(f, 'Documents', 'Report.pdf'));
// A long name without spaces is the most difficult case for the layout.
mkdirSync(join(f, 'Long'));
for (const [from, ext] of [['Documents/Report.pdf', 'pdf'], ['Documents/main.go', 'go'], ['Documents/Balcony garden.md', 'md'], ['Movies/old.avi', 'avi'], ['Movies/old.avi', 'xyz'], ['Photos/IMG_4201.jpg', 'jpg']]) if (auth === 'none') cpSync(join(f, from), join(f, 'Long', 'Some.Movie.2024.2160p.4K.WEB.x265.10bit.AAC5.1-[GROUP.NAME-OTHER].' + ext));
for (let i = 0; i < (auth === 'none' ? 10000 : 1); i++) writeFileSync(join(f, 'Many', `File ${i}.txt`), '');
writeFileSync(join(f, 'A very long file name that does not fit on the screen of a phone, version 12 final.txt'), 'x');
const env = { ...process.env, KOPPU_LISTEN: '127.0.0.1:' + port, KOPPU_DATA: join(d, 'data'), KOPPU_AUTH: auth, KOPPU_FOLDERS: auth === 'none' ? `Files=${f}` : `Files=${f},Private=${join(d, 'private')}` };
writeFileSync(join(tmpdir(), `koppu-e2e-${auth}.json`), JSON.stringify({ KOPPU_DATA: env.KOPPU_DATA, KOPPU_AUTH: auth, KOPPU_FOLDERS: env.KOPPU_FOLDERS })); // For the user command.
const s = spawn(join(import.meta.dirname, '../../bin/koppu'), ['serve'], { stdio: ['ignore', 'inherit', 'pipe'], env });
s.stderr.pipe(createWriteStream(join(tmpdir(), `koppu-e2e-${auth}.log`))); // The login test reads the setup code here.
const end = () => { s.kill(); rmSync(d, { recursive: true, force: true }); process.exit(); };
process.on('SIGTERM', end); process.on('SIGINT', end);
