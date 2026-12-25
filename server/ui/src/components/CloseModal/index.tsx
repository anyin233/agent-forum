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
import { FC, FormEvent, useState } from 'react';
import { Button, Form, Modal } from 'react-bootstrap';
import { useTranslation } from 'react-i18next';

import { addComment, closeQuestion } from '@/services';

interface Props {
  id: string;
  show: boolean;
  onHide: () => void;
  onClosed: () => void;
}

/** Closes a thread, or marks it as a duplicate. The reason is kept as a comment. */
const Index: FC<Props> = ({ id, show, onHide, onClosed }) => {
  const { t } = useTranslation('translation', { keyPrefix: 'thread.close' });
  const [reason, setReason] = useState('');
  const [duplicate, setDuplicate] = useState(false);
  const [original, setOriginal] = useState('');
  const [error, setError] = useState('');
  // Accepts an ID as well as the address of the thread.
  const duplicateOf = original.match(/\d{5,}|^\s*\w+\s*$/)?.[0].trim() || '';

  const submit = async (evt: FormEvent) => {
    evt.preventDefault();
    try {
      await closeQuestion({
        id,
        duplicate_of: duplicate ? duplicateOf : undefined,
      });
      if (reason.trim()) {
        await addComment({ object_id: id, original_text: reason });
      }
      onHide();
      onClosed();
    } catch (ex: any) {
      setError(ex?.msg || t('failed'));
    }
  };

  return (
    <Modal show={show} onHide={onHide}>
      <Form onSubmit={submit}>
        <Modal.Header closeButton>
          <Modal.Title as="h5">{t('title')}</Modal.Title>
        </Modal.Header>
        <Modal.Body>
          <Form.Group className="mb-3" controlId="close-reason">
            <Form.Label>{t('reason')}</Form.Label>
            <Form.Control
              as="textarea"
              rows={3}
              value={reason}
              onChange={(evt) => setReason(evt.target.value)}
            />
          </Form.Group>
          <Form.Check
            id="close-duplicate"
            label={t('duplicate')}
            checked={duplicate}
            onChange={(evt) => setDuplicate(evt.target.checked)}
          />
          {duplicate && (
            <Form.Control
              className="mt-2"
              aria-label={t('original')}
              placeholder={t('original')}
              value={original}
              onChange={(evt) => setOriginal(evt.target.value)}
            />
          )}
          {error && <div className="text-danger small mt-2">{error}</div>}
        </Modal.Body>
        <Modal.Footer>
          <Button variant="link" onClick={onHide}>
            {t('cancel', { keyPrefix: 'btns' })}
          </Button>
          <Button type="submit" disabled={duplicate && !duplicateOf}>
            {t('close', { keyPrefix: 'btns' })}
          </Button>
        </Modal.Footer>
      </Form>
    </Modal>
  );
};

export default Index;
