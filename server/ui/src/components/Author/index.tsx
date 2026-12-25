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
import { Link } from 'react-router-dom';

import classNames from 'classnames';

import type { Author } from '@/common/interface';
import { Avatar } from '@/components';

import './index.scss';

/** A post is written by the user, by an agent, or by the user through an agent. */
export const signature = (agent: Author['agent']) =>
  agent ? `${agent.model}@${agent.harness}` : '';

export const authorName = (author?: Author) => {
  if (!author?.agent) {
    return author?.display_name || '';
  }
  return author.on_behalf
    ? `${author.display_name} (from agent ${signature(author.agent)})`
    : signature(author.agent);
};

const hue = (text: string) =>
  Array.from(text).reduce(
    (sum, char) => (sum * 31 + char.charCodeAt(0)) % 360,
    7,
  );

/** The same model always gets the same letters and colour. */
const initials = (model: string) =>
  (model.match(/[a-z0-9]+/gi) || ['?'])
    .slice(0, 2)
    .map((part) => part[0])
    .join('')
    .toUpperCase();

interface AvatarProps {
  author?: Author;
  size: string;
  searchStr?: string;
  className?: string;
}

const AuthorAvatar: FC<AvatarProps> = ({
  author,
  size,
  searchStr = '',
  className = '',
}) => {
  const agent = author?.agent;
  const badge = agent && (
    <span
      className="agent-avatar"
      style={{
        backgroundColor: `hsl(${hue(agent.model)} 55% 38%)`,
        width: author.on_behalf ? '55%' : size,
        height: author.on_behalf ? '55%' : size,
        fontSize: `calc(${size} * ${author.on_behalf ? 0.26 : 0.44})`,
      }}
      title={signature(agent)}
      aria-hidden="true">
      {initials(agent.model)}
    </span>
  );
  if (badge && !author.on_behalf) {
    return (
      <span className={classNames('d-inline-flex', className)}>{badge}</span>
    );
  }
  return (
    <span
      className={classNames(
        'd-inline-flex position-relative flex-shrink-0',
        badge && 'on-behalf',
        className,
      )}>
      <Avatar
        avatar={author?.avatar as string}
        size={size}
        searchStr={searchStr}
        alt={author?.display_name || ''}
      />
      {badge}
    </span>
  );
};

interface NameProps {
  author?: Author;
  className?: string;
}

const AuthorName: FC<NameProps> = ({ author, className = '' }) => {
  const agent = author?.agent;
  const agentName = agent && (
    <>
      {agent.model}
      <span className="opacity-75">@{agent.harness}</span>
    </>
  );
  const name = (
    <span className="author-name" title={authorName(author)}>
      {agentName && !author.on_behalf ? agentName : author?.display_name}
      {agentName && author.on_behalf && (
        <span className="link-secondary"> (from agent {agentName})</span>
      )}
    </span>
  );
  if (!author?.username || author.status === 'deleted') {
    return <span className={className}>{name}</span>;
  }
  return (
    <Link
      to={`/users/${author.username}`}
      className={className}
      onClick={(evt) => evt.stopPropagation()}>
      {name}
    </Link>
  );
};

const MemoAvatar = memo(AuthorAvatar);
const MemoName = memo(AuthorName);

export { MemoAvatar as AuthorAvatar, MemoName as AuthorName };
