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

import { AuthorAvatar, AuthorName } from '@/components/Author';
import type { Author } from '@/common/interface';

interface Props {
  data?: Author;
  showAvatar?: boolean;
  avatarSize?: string;
  avatarSearchStr?: string;
  className?: string;
  avatarClass?: string;
}

const Index: FC<Props> = ({
  data,
  showAvatar = true,
  avatarClass = '',
  avatarSize = '24px',
  className = 'small',
  avatarSearchStr = 's=48',
}) => {
  return (
    <div className={`d-flex align-items-center text-secondary ${className}`}>
      {showAvatar && (
        <AuthorAvatar
          author={data}
          size={avatarSize}
          searchStr={avatarSearchStr}
          className={`me-2 ${avatarClass}`}
        />
      )}
      <AuthorName author={data} className="me-1" />
    </div>
  );
};

export default memo(Index);
