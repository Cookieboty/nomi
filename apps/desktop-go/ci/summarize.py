"""把 measure-* 的输出汇总成 markdown：每场景三次求和后取中位数，并列出中位那次的各进程。
如果输出目录下有 app.log（含 hostports.Stage 阶段耗时日志），同时汇总启动阶段耗时增量。"""
import csv, glob, os, re, statistics, sys
out = sys.argv[1]; lines = []
for f in sorted(glob.glob(os.path.join(out, '*-1.tsv')) + glob.glob(os.path.join(out, '*-1.csv'))):
    base = f[:-6]; ext = f[-4:]; mode_label = os.path.basename(base)
    runs = []
    for i in (1, 2, 3):
        p = f'{base}-{i}{ext}'
        if not os.path.exists(p): continue
        rows = list(csv.DictReader(open(p, encoding='utf-8-sig'), delimiter='\t' if ext == '.tsv' else ','))
        runs.append(rows)
    if ext == '.tsv':
        cols = [('footprint_mb', lambda r: float(re.sub('[^0-9.]', '', r['footprint_mb'])) * (1/1024 if r['footprint_mb'].endswith('K') else 1024 if r['footprint_mb'].endswith('G') else 1) if r['footprint_mb'] != 'NA' else None),
                ('rss_MiB', lambda r: int(r['rss_kb']) / 1024)]
    else:
        cols = [('privWS_MiB', lambda r: float(r['privWS_MiB'])), ('private_MiB', lambda r: float(r['private_MiB'])), ('ws_MiB', lambda r: float(r['ws_MiB']))]
    tot = {}
    for name, fn in cols:
        sums = []
        for rows in runs:
            v = [fn(r) for r in rows]; sums.append(None if any(x is None for x in v) else sum(v))
        ok = [s for s in sums if s is not None]
        tot[name] = f'{statistics.median(ok):.1f}' if ok else 'NA'
    detail = '; '.join(f"{r.get('name')}{'/'+r['type'] if r.get('type') else ''}=" + '/'.join(str(r.get(c[0].replace('rss_MiB','rss_kb'))) for c in cols) for r in runs[len(runs)//2]) if runs else ''
    lines.append(f"| {mode_label} | n={len(runs[0]) if runs else 0} | " + ' | '.join(f'{k}={v}' for k, v in tot.items()) + f' | {detail} |')

# 解析 hostports.Stage 启动阶段耗时（形如 "[stage] <name> +123ms" 或 "[stage] <name>: 123ms"）
stage_re = re.compile(r'\[stage\]\s+([^\r\n:]+?)(?:\s+\+|:\s*)(\d+(?:\.\d+)?)\s*(ms|s)\b')
for log_path in sorted(glob.glob(os.path.join(out, '*app*.log'))):
    stages = []
    with open(log_path, encoding='utf-8', errors='replace') as fh:
        for line in fh:
            m = stage_re.search(line)
            if m:
                val = float(m.group(2)) * (1000.0 if m.group(3) == 's' else 1.0)
                stages.append((m.group(1).strip(), val))
    if stages:
        lines.append('')
        lines.append(f'### Startup stages ({os.path.basename(log_path)})')
        lines.append('| stage | ms |')
        lines.append('| --- | ---: |')
        for name, val in stages:
            lines.append(f'| {name} | {val:.1f} |')

print('\n'.join(lines))
