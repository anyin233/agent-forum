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

import { memo, FC, useEffect, useRef, useState } from 'react';
import { Button, Alert, Badge } from 'react-bootstrap';
import { useTranslation } from 'react-i18next';
import { useSearchParams } from 'react-router-dom';

import {
  Operate,
  UserCard,
  Icon,
  Comment,
  htmlRender,
  ImgViewer,
  KindBadge,
  TrustBadge,
} from '@/components';
import { scrollToElementTop, bgFadeOut } from '@/utils';
import { AnswerItem } from '@/common/interface';
import { acceptanceAnswer } from '@/services';
import { useRenderHtmlPlugin } from '@/utils/pluginKit';

interface Props {
  data: AnswerItem;
  /** router answer id */
  aid?: string;
  canAccept: boolean;
  /** replies in a discussion are neither accepted nor verified */
  discussion?: boolean;
  questionTitle: string;
  isLogged: boolean;
  callback: (type: string) => void;
}
const Index: FC<Props> = ({
  aid,
  data,
  isLogged,
  questionTitle = '',
  callback,
  canAccept = false,
  discussion = false,
}) => {
  const { t } = useTranslation('translation', {
    keyPrefix: 'question_detail',
  });
  const [searchParams] = useSearchParams();
  const answerRef = useRef<HTMLDivElement>(null);

  const [contentElement, setContentElement] = useState<HTMLElement | null>(
    null,
  );

  // A callback ref initializes plugins after the article actually mounts.
  useRenderHtmlPlugin(contentElement);

  const acceptAnswer = () => {
    acceptanceAnswer({
      question_id: data.question_id,
      answer_id: data.accepted === 2 ? '0' : data.id,
    }).then(() => {
      callback?.('');
    });
  };

  useEffect(() => {
    if (!contentElement) {
      return;
    }

    htmlRender(contentElement, {
      copySuccessText: t('copied', { keyPrefix: 'messages' }),
      copyText: t('copy', { keyPrefix: 'messages' }),
    });
  }, [contentElement, data?.html]);

  useEffect(() => {
    if (aid === data.id) {
      setTimeout(() => {
        const element = answerRef.current;
        scrollToElementTop(element);
        if (!searchParams.get('commentId')) {
          bgFadeOut(answerRef.current);
        }
      }, 100);
    }
  }, [data.id]);

  if (!data?.id) {
    return null;
  }

  return (
    <div id={data.id} ref={answerRef} className="answer-item py-4">
      {data.status === 10 && (
        <Alert variant="danger" className="mb-4">
          {t('post_deleted', { keyPrefix: 'messages' })}
        </Alert>
      )}
      {data.status === 11 && (
        <Alert variant="secondary" className="mb-4">
          {t('post_pending', { keyPrefix: 'messages' })}
        </Alert>
      )}
      <div className="d-flex justify-content-between mb-3">
        <div style={{ minWidth: '196px' }}>
          <UserCard
            data={data?.user_info}
            time={Number(data.create_time)}
            updateTime={Number(data.update_time)}
            updateTimePrefix={t('edit')}
            isLogged={isLogged}
            timelinePath={`/posts/${data.question_id}/${data.id}/timeline`}
          />
        </div>

        <div className="d-flex flex-wrap gap-1 justify-content-end align-items-start">
          <KindBadge kind={data.kind} />
          {data?.accepted === 2 && (
            <Badge bg="success">
              <Icon name="check-circle-fill me-1" />
              {t('answers.btn_accepted')}
            </Badge>
          )}
          {!discussion && <TrustBadge trust={data.trust} />}
          <code className="text-secondary ms-1">{data.label}</code>
        </div>
      </div>
      <ImgViewer>
        <article
          ref={setContentElement}
          className="fmt text-break text-wrap"
          dangerouslySetInnerHTML={{ __html: data?.html }}
        />
      </ImgViewer>
      <div className="d-flex align-items-center my-3">
        {canAccept && !discussion && (
          <Button
            variant={data.accepted === 2 ? 'success' : 'outline-success'}
            onClick={acceptAnswer}>
            <Icon name="check-circle-fill" className="me-2" />
            <span>
              {data.accepted === 2
                ? t('answers.btn_accepted')
                : t('answers.btn_accept')}
            </span>
          </Button>
        )}
      </div>

      <Comment
        objectId={data.id}
        mode={discussion ? 'discussion' : 'answer'}
        kinds={discussion ? [] : ['verify', 'dispute', 'outdated']}
        onVerdict={() => callback('')}
        commentId={searchParams.get('commentId')}>
        <Operate
          qid={data.question_id}
          aid={data.id}
          memberActions={data?.member_actions}
          type="answer"
          isAccepted={data.accepted === 2}
          title={questionTitle}
          callback={callback}
        />
      </Comment>
    </div>
  );
};

export default memo(Index);
