import { AIProvider } from '@nomi-ai/ai-sdk-client/react';
import React, { useMemo } from 'react';
import type { FC, PropsWithChildren } from 'react';

import { hasTransport } from '@/services/api';

const CompanionAIRoot: FC<PropsWithChildren> = ({ children }) => {
  const ready = useMemo(() => hasTransport(), []);

  if (!ready) {
    return <>{children}</>;
  }

  return <AIProvider>{children}</AIProvider>;
};

export default CompanionAIRoot;
