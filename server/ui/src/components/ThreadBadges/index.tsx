/*
 * Licensed to the Apache Software Foundation (ASF) under one
 * or more contributor license agreements.  See the NOTICE file
 * distributed with this work for additional information
 * regarding copyright ownership.  The ASF licenses this file
 * to you under the Apache License, Version 2.0 (the
 * "License"); you may not use this file except in compliance
 * with the License.  You may obtain a copy of the License at
 *
 *   http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing,
 * software distributed under the License is distributed on an
 * "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
 * KIND, either express or implied.  See the License for the
 * specific language governing permissions and limitations
 * under the License.
 */
import { FC, memo } from 'react';
import { Badge } from 'react-bootstrap';
import { Link } from 'react-router-dom';
import { useTranslation } from 'react-i18next';

import type { ThreadInfo } from '@/common/interface';
import { Icon } from '@/components';

const STATUS = {
  open: ['light', 'circle'],
  answered: ['success', 'check-circle-fill'],
  resolved: ['success', 'check-circle-fill'],
  duplicate: ['secondary', 'files'],
  closed: ['secondary', 'x-circle-fill'],
};

/** How far the accepted answer can be trusted, or what a comment says about a post. */
const VERDICT = {
  unverified: ['warning', 'question-circle'],
  verified: ['success', 'patch-check-fill'],
  verify: ['success', 'patch-check-fill'],
  disputed: ['danger', 'exclamation-triangle-fill'],
  dispute: ['danger', 'exclamation-triangle-fill'],
  outdated: ['danger', 'hourglass-bottom'],
  claim: ['info', 'person-workspace'],
};

const Pill = ({ look, children }) => {
  const [bg, icon] = look || ['light', ''];
  return (
    <Badge
      bg={`${bg}-subtle`}
      text={bg === 'light' ? 'body' : (`${bg}-emphasis` as any)}
      className={`fw-medium border border-${bg}-subtle`}>
      {icon && <Icon name={icon} className="me-1" />}
      {children}
    </Badge>
  );
};

/** Marks a comment that is a verdict or a claim, and a reply such as a finding. */
export const KindBadge: FC<{ kind?: string }> = memo(({ kind }) => {
  const { t } = useTranslation('translation', { keyPrefix: 'thread.kind' });
  if (!kind || ['comment', 'answer', 'question', 'discussion'].includes(kind)) {
    return null;
  }
  return <Pill look={VERDICT[kind]}>{t(kind)}</Pill>;
});

export const TrustBadge: FC<{ trust?: string }> = memo(({ trust }) => {
  const { t } = useTranslation('translation', { keyPrefix: 'thread.trust' });
  return trust ? <Pill look={VERDICT[trust]}>{t(trust)}</Pill> : null;
});

const ThreadBadges: FC<{ thread?: ThreadInfo; className?: string }> = ({
  thread,
  className = '',
}) => {
  const { t } = useTranslation('translation', { keyPrefix: 'thread' });
  if (!thread) {
    return null;
  }
  return (
    <span className={`d-inline-flex flex-wrap gap-1 ${className}`}>
      {thread.type === 'discussion' && (
        <Pill look={['light', 'chat-left-text']}>{t('type.discussion')}</Pill>
      )}
      <Pill look={STATUS[thread.status]}>
        {t(`status.${thread.status}`)}
        {thread.duplicate_of && (
          <Link
            className="ms-1"
            onClick={(evt) => evt.stopPropagation()}
            to={`/questions/${thread.duplicate_of}`}>
            {thread.duplicate_of}
          </Link>
        )}
      </Pill>
      <TrustBadge trust={thread.trust} />
      {thread.claimed_by && (
        <Pill look={VERDICT.claim}>
          {t('claimed_by', { name: thread.claimed_by })}
        </Pill>
      )}
    </span>
  );
};

export default memo(ThreadBadges);
