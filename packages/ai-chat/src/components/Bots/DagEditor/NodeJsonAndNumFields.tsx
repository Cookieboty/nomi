import { Input, Textarea, t } from '@nomi-ai/ui';
import React from 'react';

import { isPlainObject, numCfg, prettyJson } from './nodeConfigHelpers';
import styles from './NodeInspector.module.css';

interface NodeJsonFieldProps {
  nodeId: string;
  fieldKey: string;
  label: string;
  rawVal: unknown;
  fallbackJson: string;
  jsonDrafts: Record<string, string>;
  setJsonDrafts: React.Dispatch<React.SetStateAction<Record<string, string>>>;
  setJsonErr: (msg: string) => void;
  onApply: (parsed: unknown) => void;
  requireObject?: boolean;
}

export const NodeJsonField: React.FC<NodeJsonFieldProps> = ({
  nodeId,
  fieldKey,
  label,
  rawVal,
  fallbackJson,
  jsonDrafts,
  setJsonDrafts,
  setJsonErr,
  onApply,
  requireObject = true,
}) => {
  const draft = jsonDrafts[fieldKey] ?? prettyJson(rawVal, fallbackJson);
  return (
    <div className={styles.field}>
      <label className={styles.label} htmlFor={`node-${fieldKey}-${nodeId}`}>
        {label}
      </label>
      <Textarea
        id={`node-${fieldKey}-${nodeId}`}
        className={styles.monoArea}
        value={draft}
        onChange={(e) => {
          const nextText = e.target.value;
          setJsonDrafts((prev) => ({ ...prev, [fieldKey]: nextText }));
          try {
            const parsed = JSON.parse(nextText) as unknown;
            if (requireObject && !isPlainObject(parsed)) {
              setJsonErr(String(t('ui.bots.err-invalid-json-object')));
              return;
            }
            setJsonErr('');
            onApply(parsed);
          } catch (err) {
            setJsonErr(err instanceof Error ? err.message : String(err));
          }
        }}
      />
    </div>
  );
};

interface NodeBoundedNumFieldProps {
  nodeId: string;
  cfg: Record<string, unknown>;
  setCfg: (patch: Record<string, unknown>) => void;
  fieldKey: string;
  label: string;
  fallback: number;
  min: number;
  max: number;
  numDrafts: Record<string, string>;
  setNumDrafts: React.Dispatch<React.SetStateAction<Record<string, string>>>;
}

export const NodeBoundedNumField: React.FC<NodeBoundedNumFieldProps> = ({
  nodeId,
  cfg,
  setCfg,
  fieldKey,
  label,
  fallback,
  min,
  max,
  numDrafts,
  setNumDrafts,
}) => {
  const val = numDrafts[fieldKey] ?? String(numCfg(cfg, fieldKey, fallback));
  return (
    <div className={styles.field}>
      <label className={styles.label} htmlFor={`node-${fieldKey}-${nodeId}`}>
        {label}
      </label>
      <Input
        size="sm"
        id={`node-${fieldKey}-${nodeId}`}
        type="number"
        min={min}
        max={max}
        value={val}
        onChange={(e) => {
          const raw = e.target.value;
          setNumDrafts((prev) => ({ ...prev, [fieldKey]: raw }));
          const parsed = Number(raw);
          if (raw.trim() !== '' && Number.isFinite(parsed)) {
            setCfg({ [fieldKey]: Math.max(min, Math.min(max, Math.round(parsed))) });
          }
        }}
        onBlur={() => {
          const parsed = Number(val);
          const finalVal =
            val.trim() !== '' && Number.isFinite(parsed)
              ? Math.max(min, Math.min(max, Math.round(parsed)))
              : fallback;
          setNumDrafts((prev) => ({ ...prev, [fieldKey]: String(finalVal) }));
          setCfg({ [fieldKey]: finalVal });
        }}
      />
    </div>
  );
};
