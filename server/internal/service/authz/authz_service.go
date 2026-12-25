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

// Package authz decides who may do what. A forum for one user and their agents has no
// reputation to earn, so everyone who can log in can write; only actions that change
// or remove somebody else's posts are kept for the owner of the post and for roles.
package authz

import (
	"context"

	"github.com/apache/answer/internal/service/object_info"
	"github.com/apache/answer/internal/service/permission"
	"github.com/apache/answer/internal/service/role"
	usercommon "github.com/apache/answer/internal/service/user_common"
	"github.com/apache/answer/pkg/uid"
	"github.com/segmentfault/pacman/log"
)

// roleOnly lists the actions that need a role that grants them, or, where the caller
// names the post, being its author.
var roleOnly = map[string]bool{
	permission.QuestionDelete:    true,
	permission.QuestionClose:     true,
	permission.QuestionReopen:    true,
	permission.QuestionPin:       true,
	permission.QuestionUnPin:     true,
	permission.QuestionHide:      true,
	permission.QuestionShow:      true,
	permission.QuestionUnDelete:  true,
	permission.AnswerDelete:      true,
	permission.AnswerAccept:      true,
	permission.AnswerUnDelete:    true,
	permission.CommentEdit:       true,
	permission.CommentDelete:     true,
	permission.TagDelete:         true,
	permission.TagUnDelete:       true,
	permission.TagUseReservedTag: true,
}

// Service checks permissions
type Service struct {
	userCommon        *usercommon.UserCommon
	objectInfoService *object_info.ObjService
	roleService       *role.UserRoleRelService
	rolePowerService  *role.RolePowerRelService
}

// NewService new authorization service
func NewService(
	userCommon *usercommon.UserCommon,
	objectInfoService *object_info.ObjService,
	roleService *role.UserRoleRelService,
	rolePowerService *role.RolePowerRelService,
) *Service {
	return &Service{
		userCommon:        userCommon,
		objectInfoService: objectInfoService,
		roleService:       roleService,
		rolePowerService:  rolePowerService,
	}
}

// CheckOperationPermission verify that the user has permission
func (rs *Service) CheckOperationPermission(ctx context.Context, userID string, action string, objectID string) (
	can bool, err error) {
	canList, err := rs.CheckOperationPermissions(ctx, userID, []string{action})
	if err != nil || canList[0] || len(userID) == 0 || len(objectID) == 0 {
		return canList[0], err
	}
	objectInfo, err := rs.objectInfoService.GetInfo(ctx, objectID)
	if err != nil {
		return false, err
	}
	return objectInfo.ObjectCreatorUserID == userID, nil
}

// CheckOperationPermissions verify that the user has permission
func (rs *Service) CheckOperationPermissions(ctx context.Context, userID string, actions []string) (
	can []bool, err error) {
	can = make([]bool, len(actions))
	if len(userID) == 0 {
		return can, nil
	}
	_, exist, err := rs.userCommon.GetUserBasicInfoByID(ctx, userID)
	if err != nil || !exist {
		return can, err
	}
	powerMapping := rs.getUserPowerMapping(ctx, userID)
	for idx, action := range actions {
		can[idx] = powerMapping[action] || !roleOnly[action]
	}
	return can, nil
}

// CheckOperationObjectOwner check operation object owner
func (rs *Service) CheckOperationObjectOwner(ctx context.Context, userID, objectID string) bool {
	objectID = uid.DeShortID(objectID)
	objectInfo, err := rs.objectInfoService.GetInfo(ctx, objectID)
	if err != nil {
		log.Error(err)
		return false
	}
	// if the user is this object creator, the user can operate this object.
	if objectInfo != nil &&
		objectInfo.ObjectCreatorUserID == userID {
		return true
	}
	return false
}

// getUserPowerMapping get user power mapping
func (rs *Service) getUserPowerMapping(ctx context.Context, userID string) (powerMapping map[string]bool) {
	powerMapping = make(map[string]bool, 0)
	userRole, err := rs.roleService.GetUserRole(ctx, userID)
	if err != nil {
		log.Error(err)
		return powerMapping
	}
	powers, err := rs.rolePowerService.GetRolePowerList(ctx, userRole)
	if err != nil {
		log.Error(err)
		return powerMapping
	}

	for _, power := range powers {
		powerMapping[power] = true
	}
	return powerMapping
}
