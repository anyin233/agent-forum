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

import { useMemo, useState } from 'react';
import { Form } from 'react-bootstrap';
import { Link, useSearchParams } from 'react-router-dom';
import { useTranslation } from 'react-i18next';

import { usePageTags } from '@/hooks';
import { useTechTree } from '@/services';
import { Icon } from '@/components';

import TechMap from './components/TechMap';
import { lineage, missingTechs } from './graph';

const Index = () => {
  const { t } = useTranslation('translation', { keyPrefix: 'tech' });
  const [params, setParams] = useSearchParams();
  const [text, setText] = useState('');
  const [showMentions, setShowMentions] = useState(true);
  const { data, error } = useTechTree();
  const tag = params.get('tag') || '';
  const focus = params.get('focus') || '';

  usePageTags({ title: t('title') });

  const tags = useMemo(() => {
    const count = new Map<string, number>();
    data?.forEach((n) =>
      n.tags.forEach((name) => count.set(name, (count.get(name) || 0) + 1)),
    );
    return Array.from(count).sort(([a], [b]) => a.localeCompare(b));
  }, [data]);

  const nodes = useMemo(() => {
    if (!data || !focus) {
      return data || [];
    }
    const keep = lineage(data, focus);
    return data.filter((n) => keep.has(n.slug));
  }, [data, focus]);

  const matches = useMemo(() => {
    const words = text.toLowerCase().split(/\s+/).filter(Boolean);
    if (!words.length && !tag) {
      return null;
    }
    return new Set(
      nodes
        .filter((n) => {
          const all = [n.slug, n.title, n.what, ...n.tags]
            .join('\n')
            .toLowerCase();
          return (
            (!tag || n.tags.includes(tag)) &&
            words.every((w) => all.includes(w))
          );
        })
        .map((n) => n.slug),
    );
  }, [nodes, text, tag]);

  const missing = useMemo(() => missingTechs(nodes), [nodes]);

  const setParam = (name: string, value: string) =>
    setParams(
      (prev) => {
        if (value) {
          prev.set(name, value);
        } else {
          prev.delete(name);
        }
        return prev;
      },
      { replace: true },
    );

  return (
    <div className="py-4 mb-4">
      <h3 className="mb-1">{t('title')}</h3>
      <p className="text-secondary">{t('intro')}</p>

      {error && <p className="text-danger">{t('load_failed')}</p>}

      {data?.length === 0 && (
        <div className="border rounded text-center px-3 py-5">
          <Icon name="diagram-3" size="32px" className="text-secondary" />
          <h5 className="mt-3">{t('empty_title')}</h5>
          <p className="text-secondary mb-0">{t('empty_text')}</p>
        </div>
      )}

      {!!data?.length && (
        <>
          <div className="d-flex flex-wrap align-items-center gap-2 mb-3">
            <Form.Control
              size="sm"
              type="search"
              className="w-auto"
              value={text}
              placeholder={t('filter')}
              aria-label={t('filter')}
              onChange={(e) => setText(e.target.value)}
            />
            <Form.Select
              size="sm"
              className="w-auto"
              value={tag}
              aria-label={t('all_tags')}
              onChange={(e) => setParam('tag', e.target.value)}>
              <option value="">{t('all_tags')}</option>
              {tags.map(([name, count]) => (
                <option key={name} value={name}>
                  {name} ({count})
                </option>
              ))}
            </Form.Select>
            <Form.Check
              type="switch"
              id="tech-mentions"
              className="small mb-0"
              label={t('show_mentions')}
              checked={showMentions}
              onChange={(e) => setShowMentions(e.target.checked)}
            />
            {focus && (
              <button
                type="button"
                className="btn btn-sm btn-outline-primary"
                onClick={() => setParam('focus', '')}>
                {t('lineage_of', { slug: focus })}
                <Icon name="x-lg" className="ms-2" />
              </button>
            )}
            <span className="small text-secondary ms-sm-auto">
              {matches
                ? t('x_of_y', { count: matches.size, total: nodes.length })
                : t('x_techs', { count: nodes.length })}
            </span>
          </div>

          <TechMap
            nodes={nodes}
            showMentions={showMentions}
            matches={matches}
          />
          <p className="small text-secondary mt-2">{t('legend')}</p>

          {missing.length > 0 && (
            <section className="mt-4">
              <h5>{t('missing_title')}</h5>
              <ul className="mb-0">
                {missing.map(([slug, by]) => (
                  <li key={slug}>
                    <code>{slug}</code>
                    <span className="text-secondary">
                      {' '}
                      — {t('mentioned_by')}{' '}
                      {by.map((n, i) => (
                        <span key={n.slug}>
                          {i > 0 && ', '}
                          <Link to={`/tech/${n.slug}`}>{n.title}</Link>
                        </span>
                      ))}
                    </span>
                  </li>
                ))}
              </ul>
            </section>
          )}
        </>
      )}
    </div>
  );
};

export default Index;
