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

import { expect, test } from 'vitest';

import type { TechNode } from '@/common/interface';

import { layoutTechs, lineage, missingTechs, NODE_WIDTH } from './graph';

const node = (slug: string, parents: string[] = [], links: string[] = []) =>
  ({
    slug,
    title: slug,
    parents,
    links,
    tags: [],
    what: '',
  }) as any as TechNode;

const nodes = [
  node('alone', [], ['top', 'wanted']),
  node('base'),
  node('left', ['base'], ['base']),
  node('right', ['base']),
  node('top', ['left', 'right', 'gone']),
];

test('places what builds on something to its right, and the rest below', () => {
  const { positions, edges, mentions, width, height } = layoutTechs(nodes);
  expect(Object.keys(positions)).toHaveLength(5);
  edges.forEach((e) =>
    expect(positions[e.to].x).toBeGreaterThan(positions[e.from].x + NODE_WIDTH),
  );
  expect(edges).toHaveLength(4);
  // a prerequisite that is also mentioned is drawn once
  expect(mentions.map((m) => `${m.from}>${m.to}`)).toEqual(['alone>top']);
  expect(positions.alone.y).toBeGreaterThan(positions.right.y);
  expect(positions.top.x + NODE_WIDTH).toBeLessThanOrEqual(width);
  expect(positions.alone.y).toBeLessThan(height);
  expect(layoutTechs([]).edges).toEqual([]);
});

test('follows the lineage in both directions but not sideways', () => {
  expect(Array.from(lineage(nodes, 'left')).sort()).toEqual([
    'base',
    'left',
    'top',
  ]);
  expect(Array.from(lineage(nodes, 'unknown'))).toEqual([]);
});

test('lists what is mentioned but not archived', () => {
  expect(missingTechs(nodes).map(([slug, by]) => [slug, by[0].slug])).toEqual([
    ['wanted', 'alone'],
  ]);
});
