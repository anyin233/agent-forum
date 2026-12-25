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

import { FC, PointerEvent, useEffect, useMemo, useRef, useState } from 'react';
import { Button, ButtonGroup } from 'react-bootstrap';
import { Link } from 'react-router-dom';
import { useTranslation } from 'react-i18next';

import classNames from 'classnames';

import type { TechNode } from '@/common/interface';
import { Icon } from '@/components';
import { layoutTechs, lineage, NODE_HEIGHT, NODE_WIDTH } from '../../graph';

import './index.scss';

interface Props {
  nodes: TechNode[];
  showMentions: boolean;
  /** Technologies that match the filter, or null if there is none. */
  matches: Set<string> | null;
}

const MIN_SCALE = 0.3;
const MAX_SCALE = 1.5;

/** Technologies of the same field get the same colour. */
const hue = (text: string) =>
  Array.from(text).reduce((sum, c) => (sum * 31 + c.charCodeAt(0)) % 360, 7);

const TechMap: FC<Props> = ({ nodes, showMentions, matches }) => {
  const { t } = useTranslation('translation', { keyPrefix: 'tech' });
  const view = useRef<HTMLDivElement>(null);
  const drag = useRef({ on: false, moved: false, x: 0, y: 0 });
  const [scale, setScale] = useState(1);
  const [active, setActive] = useState('');
  const graph = useMemo(() => layoutTechs(nodes), [nodes]);

  const near = useMemo(() => {
    if (!active) {
      return null;
    }
    const found = lineage(nodes, active);
    if (showMentions) {
      graph.mentions.forEach((m) => {
        if (m.from === active) found.add(m.to);
        if (m.to === active) found.add(m.from);
      });
    }
    return found;
  }, [active, nodes, graph, showMentions]);

  const fit = () => {
    const width = view.current?.clientWidth || graph.width;
    setScale(Math.min(1, Math.max(0.6, width / graph.width)));
  };
  useEffect(fit, [graph]);

  const zoom = (factor: number) =>
    setScale((s) => Math.min(MAX_SCALE, Math.max(MIN_SCALE, s * factor)));

  // Touch scrolls by itself. A mouse drags the map.
  const onPointerDown = (e: PointerEvent) => {
    drag.current = {
      on: e.pointerType === 'mouse' && e.button === 0,
      moved: false,
      x: e.clientX,
      y: e.clientY,
    };
  };
  const onPointerMove = (e: PointerEvent) => {
    const d = drag.current;
    if (!d.on || !view.current) {
      return;
    }
    if (e.buttons === 0) {
      d.on = false; // released outside
      return;
    }
    if (!d.moved && Math.hypot(e.clientX - d.x, e.clientY - d.y) < 4) {
      return;
    }
    d.moved = true;
    view.current.scrollBy(d.x - e.clientX, d.y - e.clientY);
    d.x = e.clientX;
    d.y = e.clientY;
  };

  const dim = (...slugs: string[]) =>
    slugs.some((s) => (near ? !near.has(s) : matches && !matches.has(s)));

  return (
    <div className="tech-map border rounded position-relative">
      <ButtonGroup size="sm" className="tech-map-zoom">
        <Button
          variant="outline-secondary"
          aria-label={t('zoom_out')}
          title={t('zoom_out')}
          onClick={() => zoom(1 / 1.25)}>
          <Icon name="dash-lg" />
        </Button>
        <Button
          variant="outline-secondary"
          aria-label={t('zoom_fit')}
          title={t('zoom_fit')}
          onClick={fit}>
          <Icon name="arrows-angle-contract" />
        </Button>
        <Button
          variant="outline-secondary"
          aria-label={t('zoom_in')}
          title={t('zoom_in')}
          onClick={() => zoom(1.25)}>
          <Icon name="plus-lg" />
        </Button>
      </ButtonGroup>
      <div
        ref={view}
        className="tech-map-view"
        onPointerDown={onPointerDown}
        onPointerMove={onPointerMove}
        onPointerUp={() => {
          drag.current.on = false;
        }}
        onClickCapture={(e) => {
          if (drag.current.moved) {
            e.preventDefault();
            e.stopPropagation();
            drag.current.moved = false;
          }
        }}>
        <div
          style={{ width: graph.width * scale, height: graph.height * scale }}>
          <div
            className="tech-map-canvas"
            style={{
              width: graph.width,
              height: graph.height,
              transform: `scale(${scale})`,
            }}>
            <svg width={graph.width} height={graph.height} aria-hidden="true">
              <defs>
                <marker
                  id="tech-arrow"
                  viewBox="0 0 8 8"
                  refX="7"
                  refY="4"
                  markerWidth="7"
                  markerHeight="7"
                  orient="auto">
                  <path d="M0,0L8,4L0,8z" />
                </marker>
              </defs>
              {showMentions &&
                graph.mentions.map((e) => (
                  <path
                    key={`${e.from}>${e.to}`}
                    className={classNames('mention', {
                      dim: dim(e.from, e.to),
                      lit: near && (e.from === active || e.to === active),
                    })}
                    d={e.path}
                  />
                ))}
              {graph.edges.map((e) => (
                <path
                  key={`${e.from}>${e.to}`}
                  className={classNames('needs', {
                    dim: dim(e.from, e.to),
                    lit: near && !dim(e.from, e.to),
                  })}
                  d={e.path}
                  markerEnd="url(#tech-arrow)"
                />
              ))}
            </svg>
            {nodes.map((n) => (
              <Link
                key={n.slug}
                to={`/tech/${n.slug}`}
                draggable={false}
                title={n.what}
                className={classNames('tech-node', {
                  dim: dim(n.slug),
                  retired: n.status === 'retired',
                })}
                style={{
                  left: graph.positions[n.slug].x,
                  top: graph.positions[n.slug].y,
                  width: NODE_WIDTH,
                  height: NODE_HEIGHT,
                  borderLeftColor: `hsl(${hue(n.tags[0] || '')} 55% 50%)`,
                }}
                onMouseEnter={() => !drag.current.on && setActive(n.slug)}
                onMouseLeave={() => setActive('')}
                onFocus={() => setActive(n.slug)}
                onBlur={() => setActive('')}>
                <span className="tech-node-title">{n.title}</span>
                <span className="tech-node-tags">
                  {n.status === 'retired' && `${t('status.retired')} · `}
                  {n.tags.join(' · ')}
                </span>
              </Link>
            ))}
          </div>
        </div>
      </div>
    </div>
  );
};

export default TechMap;
