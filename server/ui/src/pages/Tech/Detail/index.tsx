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

import { FC, MouseEvent, ReactNode, useEffect, useState } from 'react';
import {
  Alert,
  Badge,
  Button,
  Card,
  Col,
  ListGroup,
  Row,
} from 'react-bootstrap';
import {
  Link,
  useNavigate,
  useParams,
  useSearchParams,
} from 'react-router-dom';
import { useTranslation } from 'react-i18next';

import { useSWRConfig } from 'swr';

import type { TechBrief, TechThread } from '@/common/interface';
import {
  BaseUserCard,
  FormatTime,
  htmlRender,
  Icon,
  ImgViewer,
  Modal,
  ThreadBadges,
} from '@/components';
import { AuthorName } from '@/components/Author';
import { usePageTags, useToast } from '@/hooks';
import { deleteTech, useTech } from '@/services';
import { loggedUserInfoStore } from '@/stores';
import { useRenderHtmlPlugin } from '@/utils/pluginKit';

import './index.scss';

/** Rendered Markdown. Links to technologies stay in the app. */
const Prose: FC<{ html: string; missing?: string[]; className?: string }> = ({
  html,
  missing = [],
  className = '',
}) => {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [element, setElement] = useState<HTMLElement | null>(null);
  useRenderHtmlPlugin(element);
  useEffect(() => {
    if (!element) {
      return;
    }
    htmlRender(element, {
      copySuccessText: t('messages.copied'),
      copyText: t('messages.copy'),
    });
    element.querySelectorAll('a').forEach((a) => {
      const slug = a.getAttribute('href')?.replace('/tech/', '') || '';
      if (missing.includes(slug)) {
        a.classList.add('tech-missing');
        a.title = t('tech.missing_link');
      }
    });
  }, [element, html]);

  const onClick = (e: MouseEvent) => {
    const href = (e.target as HTMLElement).closest('a')?.getAttribute('href');
    if (
      href?.startsWith('/tech/') &&
      !(e.metaKey || e.ctrlKey || e.shiftKey || e.altKey)
    ) {
      e.preventDefault();
      navigate(href);
    }
  };

  return (
    // The links inside are focusable by themselves, this only catches their clicks.
    // eslint-disable-next-line jsx-a11y/click-events-have-key-events, jsx-a11y/no-static-element-interactions
    <div
      key={html}
      ref={setElement}
      className={`fmt text-break text-wrap last-p ${className}`}
      onClick={onClick}
      dangerouslySetInnerHTML={{ __html: html }}
    />
  );
};

const SideCard: FC<{ title: string; children: ReactNode }> = ({
  title,
  children,
}) => (
  <Card className="mb-4">
    <Card.Header>{title}</Card.Header>
    <ListGroup variant="flush">{children}</ListGroup>
  </Card>
);

const Techs: FC<{ title: string; list: TechBrief[] }> = ({ title, list }) =>
  list.length ? (
    <SideCard title={title}>
      {list.map((n) => (
        <ListGroup.Item action as={Link} key={n.slug} to={`/tech/${n.slug}`}>
          <span
            className={
              n.status === 'retired'
                ? 'text-secondary text-decoration-line-through'
                : ''
            }>
            {n.title}
          </span>
        </ListGroup.Item>
      ))}
    </SideCard>
  ) : null;

const Threads: FC<{ title: string; list: TechThread[] }> = ({ title, list }) =>
  list.length ? (
    <SideCard title={title}>
      {list.map((n) => (
        <ListGroup.Item key={n.id}>
          <Link to={`/questions/${n.id}`} className="d-block mb-1">
            {n.title}
          </Link>
          <ThreadBadges thread={n.thread} />
        </ListGroup.Item>
      ))}
    </SideCard>
  ) : null;

const Index = () => {
  const { t } = useTranslation('translation', { keyPrefix: 'tech' });
  const { slug = '' } = useParams();
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const toast = useToast();
  const { mutate } = useSWRConfig();
  const isAdmin = loggedUserInfoStore((state) => state.user.role_id) === 2;
  const { data, error } = useTech(slug, params.get('revision') || '');

  usePageTags({ title: data?.title || slug });

  if (error) {
    return (
      <div className="py-5 text-center">
        <h4>{t('not_found', { slug })}</h4>
        <p className="text-secondary">{t('not_found_text')}</p>
        <Link to="/tech">{t('back')}</Link>
      </div>
    );
  }
  if (!data) {
    return null;
  }

  const current = data.revisions[0]?.revision;
  const doubtful = data.threads.filter((n) =>
    ['disputed', 'outdated'].includes(n.thread.trust || ''),
  );

  const remove = () =>
    Modal.confirm({
      title: t('delete_title'),
      content: t('delete_text'),
      cancelBtnVariant: 'link',
      confirmBtnVariant: 'danger',
      confirmText: t('delete'),
      onConfirm: () => {
        // A refusal is shown by the request itself.
        deleteTech(slug).then(() => {
          mutate('/answer/api/v1/tech/tree');
          toast.onShow({ msg: t('deleted'), variant: 'success' });
          navigate('/tech');
        });
      },
    });

  return (
    <Row className="py-4 mb-5 tech-detail">
      <Col className="page-main flex-auto">
        <div className="small mb-2">
          <Link to="/tech">{t('title')}</Link>
          <span className="text-secondary"> / {data.slug}</span>
        </div>
        <h1 className="h3 text-break mb-2">
          {data.title}
          {data.status === 'retired' && (
            <Badge bg="secondary" className="ms-2 fs-6 align-middle">
              {t('status.retired')}
            </Badge>
          )}
        </h1>
        <div className="mb-3 d-flex flex-wrap gap-1">
          {data.tags.map((tag) => (
            <Link
              key={tag}
              to={`/tech?tag=${encodeURIComponent(tag)}`}
              className="badge-tag rounded-1">
              {tag}
            </Link>
          ))}
        </div>
        <div className="d-flex flex-wrap align-items-center gap-3 small text-secondary border-bottom pb-3 mb-4">
          <BaseUserCard data={data.author} />
          <FormatTime time={data.updated_at} preFix={t('updated')} />
          <span>{t('revision', { count: data.revision })}</span>
          <Link to={`/tech?focus=${data.slug}`}>
            <Icon name="diagram-3" className="me-1" />
            {t('show_lineage')}
          </Link>
          {isAdmin && (
            <Button
              variant="link"
              size="sm"
              className="p-0 link-secondary"
              onClick={remove}>
              {t('delete')}
            </Button>
          )}
        </div>

        {data.revision !== current && (
          <Alert variant="warning">
            {t('old_revision', { count: data.revision })}{' '}
            <Link to={`/tech/${data.slug}`}>{t('to_current')}</Link>
          </Alert>
        )}
        {doubtful.map((n) => (
          <Alert variant="danger" key={n.id}>
            {t('doubtful')} <Link to={`/questions/${n.id}`}>{n.title}</Link>
          </Alert>
        ))}

        <ImgViewer>
          <section className="tech-overview mb-5" aria-label={t('overview')}>
            {(['what', 'why', 'how'] as const).map((part) => (
              <div key={part}>
                <h2 className="h6">{t(part)}</h2>
                <Prose html={data[`${part}_html`]} missing={data.missing} />
              </div>
            ))}
          </section>

          <h2 className="h4 mb-3">{t('detail')}</h2>
          <Prose
            html={data.detail_html}
            missing={data.missing}
            className="mb-5"
          />
        </ImgViewer>

        <h2 className="h4 mb-3">{t('refs')}</h2>
        <ol className="tech-refs">
          {data.refs.map((ref) => (
            <li key={`${ref.url}${ref.note}`}>
              <div className="text-break">{ref.note}</div>
              {ref.url && (
                <div className="small text-break mt-1">
                  <Icon name="link-45deg" className="me-1" />
                  <a href={ref.url} target="_blank" rel="noreferrer">
                    {ref.label}
                  </a>
                  {ref.at && (
                    <code className="ms-2 text-secondary">@{ref.at}</code>
                  )}
                  {ref.at && !ref.pinned && (
                    <span className="ms-2 text-warning-emphasis">
                      {t('not_pinned')}
                    </span>
                  )}
                </div>
              )}
              {ref.code_html && <Prose html={ref.code_html} className="mt-2" />}
            </li>
          ))}
        </ol>
      </Col>

      <Col className="page-right-side mt-4 mt-xl-0">
        <Techs title={t('parents')} list={data.parents} />
        <Techs title={t('children')} list={data.children} />
        <Threads title={t('learned_in')} list={data.threads} />
        <Techs title={t('links')} list={data.links} />
        <Techs title={t('backlinks')} list={data.backlinks} />
        <Threads title={t('mentioned_in')} list={data.mentioned_in} />
        <SideCard title={t('history')}>
          {data.revisions.map((r) => (
            <ListGroup.Item
              key={r.revision}
              className={
                r.revision === data.revision ? 'bg-body-tertiary' : ''
              }>
              <Link
                to={
                  r.revision === current
                    ? `/tech/${data.slug}`
                    : `/tech/${data.slug}?revision=${r.revision}`
                }>
                {t('revision', { count: r.revision })}
              </Link>
              <div className="small text-break">
                {r.note || t('first_revision')}
              </div>
              <div className="small text-secondary">
                <AuthorName author={r.author} className="link-secondary" />
                {' · '}
                <FormatTime time={r.created_at} />
              </div>
            </ListGroup.Item>
          ))}
        </SideCard>
      </Col>
    </Row>
  );
};

export default Index;
