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

import { Graph, layout } from '@dagrejs/dagre';

import type { TechNode } from '@/common/interface';

export const NODE_WIDTH = 208;
export const NODE_HEIGHT = 68;
const GAP_X = 72;
const GAP_Y = 20;
const MARGIN = 16;

interface Point {
  x: number;
  y: number;
}

export interface Edge {
  from: string;
  to: string;
  path: string;
}

export interface TechGraph {
  width: number;
  height: number;
  /** top left corner of each node */
  positions: Record<string, Point>;
  /** from a prerequisite to what builds on it */
  edges: Edge[];
  /** from a technology to one that its text mentions */
  mentions: Edge[];
}

/** A smooth line through the points: straight pieces with rounded corners. */
const smooth = (points: Point[]) => {
  const [first, ...rest] = points;
  let path = `M${first.x},${first.y}`;
  rest.forEach((p, i) => {
    const next = rest[i + 1];
    if (next) {
      path += `Q${p.x},${p.y} ${(p.x + next.x) / 2},${(p.y + next.y) / 2}`;
    } else {
      path += `L${p.x},${p.y}`;
    }
  });
  return path;
};

/**
 * Places every technology to the right of what it builds on. Those without any such
 * relation follow below in a grid, because as one column they would hide the tree.
 */
export const layoutTechs = (nodes: TechNode[], columns = 4): TechGraph => {
  const known = new Set(nodes.map((n) => n.slug));
  const related = new Set<string>();
  const graph = new Graph()
    .setGraph({
      rankdir: 'LR',
      nodesep: GAP_Y,
      ranksep: GAP_X,
      marginx: MARGIN,
      marginy: MARGIN,
    })
    .setDefaultEdgeLabel(() => ({}));
  nodes.forEach((n) => {
    n.parents
      .filter((parent) => known.has(parent))
      .forEach((parent) => {
        related.add(parent);
        related.add(n.slug);
      });
  });
  nodes.forEach((n) => {
    if (related.has(n.slug)) {
      graph.setNode(n.slug, { width: NODE_WIDTH, height: NODE_HEIGHT });
    }
  });
  nodes.forEach((n) =>
    n.parents
      .filter((parent) => known.has(parent))
      .forEach((parent) => graph.setEdge(parent, n.slug)),
  );

  const positions: TechGraph['positions'] = {};
  let width = 0;
  let height = 0;
  let edges: Edge[] = [];
  if (related.size) {
    layout(graph);
    graph.nodes().forEach((slug) => {
      const { x = 0, y = 0 } = graph.node(slug);
      positions[slug] = { x: x - NODE_WIDTH / 2, y: y - NODE_HEIGHT / 2 };
    });
    edges = graph.edges().map((e) => ({
      from: e.v,
      to: e.w,
      path: smooth(graph.edge(e).points as Point[]),
    }));
    width = graph.graph().width || 0;
    height = graph.graph().height || 0;
  }

  const alone = nodes.filter((n) => !related.has(n.slug));
  alone.forEach((n, i) => {
    const column = i % columns;
    const row = Math.floor(i / columns);
    positions[n.slug] = {
      x: MARGIN + column * (NODE_WIDTH + GAP_Y),
      y: (height || MARGIN) + row * (NODE_HEIGHT + GAP_Y),
    };
    width = Math.max(width, positions[n.slug].x + NODE_WIDTH + MARGIN);
  });
  if (alone.length) {
    const last = positions[alone[alone.length - 1].slug];
    height = last.y + NODE_HEIGHT + MARGIN;
  }

  const mentions: Edge[] = [];
  nodes.forEach((n) =>
    n.links
      .filter((to) => known.has(to) && !n.parents.includes(to))
      .forEach((to) => {
        const a = positions[n.slug];
        const b = positions[to];
        const dx = b.x - a.x;
        const dy = b.y - a.y;
        // The nodes cover the ends. The bow keeps the line off nodes in between.
        mentions.push({
          from: n.slug,
          to,
          path: `M${a.x + NODE_WIDTH / 2},${a.y + NODE_HEIGHT / 2}q${
            dx / 2 - dy * 0.15
          },${dy / 2 + dx * 0.15} ${dx},${dy}`,
        });
      }),
  );
  return { width, height, positions, edges, mentions };
};

/** The technology with everything it needs and everything that needs it. */
export const lineage = (nodes: TechNode[], slug: string) => {
  const parents = new Map(nodes.map((n) => [n.slug, n.parents]));
  const children = new Map<string, string[]>();
  nodes.forEach((n) =>
    n.parents.forEach((p) =>
      children.set(p, [...(children.get(p) || []), n.slug]),
    ),
  );
  const found = new Set<string>();
  const walk = (from: string, next: Map<string, string[]>) => {
    const seen = new Set<string>();
    const todo = [from];
    while (todo.length) {
      const current = todo.pop() as string;
      if (!seen.has(current) && parents.has(current)) {
        seen.add(current);
        found.add(current);
        todo.push(...(next.get(current) || []));
      }
    }
  };
  walk(slug, parents);
  walk(slug, children);
  return found;
};

/** Mentioned slugs that no technology has, with the technologies that mention them. */
export const missingTechs = (nodes: TechNode[]) => {
  const known = new Set(nodes.map((n) => n.slug));
  const missing = new Map<string, TechNode[]>();
  nodes.forEach((n) =>
    n.links
      .filter((slug) => !known.has(slug))
      .forEach((slug) => missing.set(slug, [...(missing.get(slug) || []), n])),
  );
  return Array.from(missing).sort(([a], [b]) => a.localeCompare(b));
};
