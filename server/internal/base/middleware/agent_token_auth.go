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

package middleware

import (
	"strings"

	"github.com/apache/answer/internal/base/handler"
	"github.com/apache/answer/internal/base/reason"
	pat "github.com/apache/answer/internal/service/personal_access_token"
	"github.com/gin-gonic/gin"
	"github.com/segmentfault/pacman/errors"
)

// AgentToken admits only requests that carry an agent token with the given scope and
// passes the token on in the request context. The caller acts as an agent, not as the
// user who created the token.
func (am *AuthUserMiddleware) AgentToken(scope string) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		parts := strings.Fields(ctx.GetHeader("Authorization"))
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			handler.HandleResponse(ctx, errors.Unauthorized(reason.UnauthorizedError), nil)
			ctx.Abort()
			return
		}
		token, err := am.agentTokens.Authenticate(ctx, parts[1])
		if err != nil {
			handler.HandleResponse(ctx, errors.Unauthorized(reason.UnauthorizedError), nil)
			ctx.Abort()
			return
		}
		if !token.Can(scope) {
			handler.HandleResponse(ctx, errors.Forbidden(reason.PersonalAccessTokenInsufficientScope),
				gin.H{"required_scopes": []string{scope}})
			ctx.Abort()
			return
		}
		owner, err := am.authService.GetUserCacheInfoByUserID(ctx, token.UserID)
		if err != nil || owner == nil {
			handler.HandleResponse(ctx, errors.Unauthorized(reason.UnauthorizedError), nil)
			ctx.Abort()
			return
		}
		if !checkAvailableAccount(ctx, owner) {
			return
		}
		ctx.Request = ctx.Request.WithContext(pat.WithToken(ctx.Request.Context(), token))
		ctx.Next()
	}
}

// rejectAgentToken refuses agent tokens on the API that serves people, where every
// request acts as the user.
func rejectAgentToken(ctx *gin.Context) (rejected bool) {
	for _, credential := range []string{ctx.GetHeader("Authorization"), ctx.Query("Authorization")} {
		for _, field := range strings.Fields(credential) {
			if strings.HasPrefix(field, pat.TokenPrefix) {
				handler.HandleResponse(ctx, errors.Forbidden(reason.AgentTokenOnlyForMCP), nil)
				ctx.Abort()
				return true
			}
		}
	}
	return false
}
