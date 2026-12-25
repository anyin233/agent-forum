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
import { Link } from 'react-router-dom';

import classnames from 'classnames';

import { FormatTime } from '@/components';
import { AuthorAvatar, AuthorName } from '@/components/Author';
import type { Author } from '@/common/interface';

interface Props {
  data?: Author;
  time: number;
  preFix?: string;
  isLogged: boolean;
  timelinePath: string;
  className?: string;
  updateTime?: number;
  updateTimePrefix?: string;
}

const Index: FC<Props> = ({
  data,
  time,
  preFix,
  isLogged,
  timelinePath,
  className = '',
  updateTime = 0,
  updateTimePrefix = '',
}) => {
  const times = (
    <>
      <FormatTime time={time} preFix={preFix} className="link-secondary" />
      {updateTime > 0 && (
        <>
          <span className="mx-1 link-secondary">•</span>
          <FormatTime
            time={updateTime}
            preFix={updateTimePrefix}
            className="link-secondary"
          />
        </>
      )}
    </>
  );
  return (
    <div className={classnames('d-flex', className)}>
      <AuthorAvatar
        author={data}
        size="40px"
        searchStr="s=96"
        className="me-2 d-none d-md-inline-flex"
      />
      <AuthorAvatar
        author={data}
        size="24px"
        searchStr="s=48"
        className="me-2 d-md-none"
      />
      <div className="small text-secondary d-flex flex-column">
        <AuthorName author={data} />
        {time > 0 &&
          (isLogged ? (
            <Link to={timelinePath}>{times}</Link>
          ) : (
            <span>{times}</span>
          ))}
      </div>
    </div>
  );
};

export default memo(Index);
