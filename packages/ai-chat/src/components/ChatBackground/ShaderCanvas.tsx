import React, { useEffect, useRef, useState } from 'react';

import type { WorkbenchShaderPreset } from '../../services/workbench';

const VERTEX_SHADER = `
attribute vec2 a_pos;
varying vec2 v_uv;
void main() {
  v_uv = a_pos * 0.5 + 0.5;
  gl_Position = vec4(a_pos, 0.0, 1.0);
}
`;

export const SHADER_PRESETS: Record<Exclude<WorkbenchShaderPreset, 'custom' | ''>, string> = {
  aurora: `
precision mediump float;
uniform float u_time;
uniform vec2 u_res;
varying vec2 v_uv;
void main() {
  vec2 uv = v_uv;
  float t = u_time * 0.35;
  float w1 = sin(uv.x * 4.0 + t) * 0.5 + 0.5;
  float w2 = cos(uv.x * 3.0 - t * 1.3 + uv.y * 2.5) * 0.5 + 0.5;
  float band = smoothstep(0.15, 0.85, sin(uv.y * 3.5 + w1 * 2.0 + t * 0.5) * 0.5 + 0.5);
  vec3 c1 = vec3(0.04, 0.07, 0.14);
  vec3 c2 = vec3(0.08, 0.58, 0.54);
  vec3 c3 = vec3(0.46, 0.25, 0.78);
  vec3 col = mix(c1, mix(c2, c3, w2), band * 0.85);
  gl_FragColor = vec4(col, 1.0);
}`,
  'cyber-grid': `
precision mediump float;
uniform float u_time;
uniform vec2 u_res;
varying vec2 v_uv;
void main() {
  vec2 uv = (v_uv - 0.5) * vec2(u_res.x / max(u_res.y, 1.0), 1.0);
  float horizon = 0.08;
  vec3 sky = mix(vec3(0.03, 0.02, 0.09), vec3(0.18, 0.04, 0.24), clamp(v_uv.y, 0.0, 1.0));
  if (uv.y < horizon) {
    float z = 0.28 / max(horizon - uv.y, 0.005);
    float gx = abs(fract(uv.x * z * 1.8) - 0.5);
    float gz = abs(fract(z * 1.4 - u_time * 1.2) - 0.5);
    float line = smoothstep(0.06, 0.0, min(gx, gz));
    float fade = clamp(1.0 / (1.0 + z * 0.12), 0.0, 1.0);
    vec3 gridCol = mix(vec3(0.02, 0.02, 0.06), vec3(0.0, 0.88, 0.95), line * fade);
    gl_FragColor = vec4(gridCol, 1.0);
  } else {
    gl_FragColor = vec4(sky, 1.0);
  }
}`,
  rain: `
precision mediump float;
uniform float u_time;
uniform vec2 u_res;
varying vec2 v_uv;
float hash(vec2 p) { return fract(sin(dot(p, vec2(127.1, 311.7))) * 43758.5453); }
void main() {
  vec2 uv = v_uv;
  vec3 bg = mix(vec3(0.04, 0.06, 0.11), vec3(0.09, 0.13, 0.20), uv.y);
  float acc = 0.0;
  for (int i = 0; i < 3; i++) {
    float fi = float(i + 1);
    vec2 grid = vec2(32.0 * fi, 8.0 * fi);
    vec2 st = uv * grid + vec2(0.0, u_time * (2.5 + fi));
    vec2 id = floor(st);
    vec2 f = fract(st);
    float n = hash(id);
    float drop = smoothstep(0.12, 0.0, abs(f.x - 0.5)) * smoothstep(0.0, 0.9, f.y) * step(0.75, n);
    acc += drop * (0.45 / fi);
  }
  gl_FragColor = vec4(bg + vec3(0.45, 0.72, 0.95) * acc, 1.0);
}`,
  particles: `
precision mediump float;
uniform float u_time;
uniform vec2 u_res;
varying vec2 v_uv;
float hash(vec2 p) { return fract(sin(dot(p, vec2(41.3, 289.1))) * 43758.5453); }
void main() {
  vec2 uv = v_uv * vec2(u_res.x / max(u_res.y, 1.0), 1.0);
  vec3 col = mix(vec3(0.04, 0.04, 0.07), vec3(0.11, 0.08, 0.15), v_uv.y);
  for (int i = 0; i < 16; i++) {
    float fi = float(i);
    vec2 seed = vec2(fi * 1.7, fi * 2.3);
    vec2 pos = vec2(
      fract(hash(seed) + u_time * 0.03 * (hash(seed + 3.1) - 0.5)),
      fract(hash(seed + 1.9) + u_time * 0.05 * (0.3 + hash(seed + 7.2)))
    );
    pos.x *= u_res.x / max(u_res.y, 1.0);
    float d = length(uv - pos);
    float glow = 0.0025 / (d * d + 0.0008);
    col += glow * mix(vec3(0.95, 0.55, 0.35), vec3(0.42, 0.75, 0.98), hash(seed + 5.5)) * 0.35;
  }
  gl_FragColor = vec4(col, 1.0);
}`,
};

function compileShader(gl: WebGLRenderingContext, type: number, src: string): WebGLShader | null {
  const shader = gl.createShader(type);
  if (!shader) return null;
  gl.shaderSource(shader, src);
  gl.compileShader(shader);
  if (!gl.getShaderParameter(shader, gl.COMPILE_STATUS)) {
    gl.deleteShader(shader);
    return null;
  }
  return shader;
}

export interface ShaderCanvasProps {
  preset?: WorkbenchShaderPreset;
  customCode?: string;
  speed?: number;
  className?: string;
  style?: React.CSSProperties;
}

export const ShaderCanvas: React.FC<ShaderCanvasProps> = ({
  preset = 'aurora',
  customCode,
  speed = 1,
  className,
  style,
}) => {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const [failed, setFailed] = useState(false);

  const fragmentSource =
    preset === 'custom' && customCode?.trim()
      ? customCode
      : SHADER_PRESETS[
          (preset && preset !== 'custom' ? preset : 'aurora') as keyof typeof SHADER_PRESETS
        ];

  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    let gl: WebGLRenderingContext | null = null;
    try {
      gl = canvas.getContext('webgl', { alpha: true, antialias: false });
    } catch {
      gl = null;
    }
    if (!gl) {
      setFailed(true);
      return;
    }

    const vs = compileShader(gl, gl.VERTEX_SHADER, VERTEX_SHADER);
    const fs = compileShader(gl, gl.FRAGMENT_SHADER, fragmentSource);
    if (!vs || !fs) {
      if (vs) gl.deleteShader(vs);
      if (fs) gl.deleteShader(fs);
      setFailed(true);
      return;
    }
    const prog = gl.createProgram();
    if (!prog) {
      gl.deleteShader(vs);
      gl.deleteShader(fs);
      setFailed(true);
      return;
    }
    gl.attachShader(prog, vs);
    gl.attachShader(prog, fs);
    gl.linkProgram(prog);
    if (!gl.getProgramParameter(prog, gl.LINK_STATUS)) {
      gl.deleteProgram(prog);
      gl.deleteShader(vs);
      gl.deleteShader(fs);
      setFailed(true);
      return;
    }
    setFailed(false);

    const buf = gl.createBuffer();
    gl.bindBuffer(gl.ARRAY_BUFFER, buf);
    gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1, -1, 1, -1, -1, 1, 1, 1]), gl.STATIC_DRAW);
    const locPos = gl.getAttribLocation(prog, 'a_pos');
    const locTime = gl.getUniformLocation(prog, 'u_time');
    const locRes = gl.getUniformLocation(prog, 'u_res');

    let rafId = 0;
    const start = performance.now();

    const draw = () => {
      if (!gl || document.hidden) {
        rafId = 0;
        return;
      }
      const dpr = Math.min(window.devicePixelRatio || 1, 1.5);
      const w = Math.max(1, Math.floor(canvas.clientWidth * dpr));
      const h = Math.max(1, Math.floor(canvas.clientHeight * dpr));
      if (canvas.width !== w || canvas.height !== h) {
        canvas.width = w;
        canvas.height = h;
      }
      gl.viewport(0, 0, w, h);
      gl.useProgram(prog);
      gl.bindBuffer(gl.ARRAY_BUFFER, buf);
      gl.enableVertexAttribArray(locPos);
      gl.vertexAttribPointer(locPos, 2, gl.FLOAT, false, 0, 0);
      if (locTime) gl.uniform1f(locTime, ((performance.now() - start) / 1000) * speed);
      if (locRes) gl.uniform2f(locRes, w, h);
      gl.drawArrays(gl.TRIANGLE_STRIP, 0, 4);
      rafId = requestAnimationFrame(draw);
    };

    const onVisibility = () => {
      if (!document.hidden && !rafId) {
        rafId = requestAnimationFrame(draw);
      }
    };
    document.addEventListener('visibilitychange', onVisibility);
    rafId = requestAnimationFrame(draw);

    return () => {
      document.removeEventListener('visibilitychange', onVisibility);
      if (rafId) cancelAnimationFrame(rafId);
      gl?.deleteBuffer(buf);
      gl?.deleteProgram(prog);
      gl?.deleteShader(vs);
      gl?.deleteShader(fs);
    };
  }, [fragmentSource, speed]);

  if (failed) {
    return (
      <div
        className={className}
        style={{
          ...style,
          background:
            'radial-gradient(circle at 20% 20%, rgba(56, 189, 248, 0.25), transparent 60%), linear-gradient(135deg, #0b1020, #1a1033)',
        }}
      />
    );
  }

  return <canvas ref={canvasRef} className={className} style={style} />;
};
