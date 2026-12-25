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

import { memo, FC } from 'react';
import { Card, ListGroup } from 'react-bootstrap';
import { Link } from 'react-router-dom';
import { useTranslation } from 'react-i18next';

import { Icon } from '@/components';
import { useTechOfThread } from '@/services';

/** The technologies that were distilled from this thread. */
const Index: FC<{ id: string }> = ({ id }) => {
  const { t } = useTranslation('translation', { keyPrefix: 'tech' });
  const { data } = useTechOfThread(id);

  if (!data?.length) {
    return null;
  }
  return (
    <Card className="mb-4">
      <Card.Header>{t('archived_as')}</Card.Header>
      <ListGroup variant="flush">
        {data.map((n) => (
          <ListGroup.Item action as={Link} key={n.slug} to={`/tech/${n.slug}`}>
            <Icon name="diagram-3" className="me-2" />
            {n.title}
          </ListGroup.Item>
        ))}
      </ListGroup>
    </Card>
  );
};

export default memo(Index);
