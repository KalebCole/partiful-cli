package app

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/KalebCole/partiful-cli/internal/remote"
)

type rsvpPreview struct {
	Operation     string                     `json:"operation"`
	Mode          string                     `json:"mode"`
	Input         any                        `json:"input"`
	Request       rsvpPreviewAddGuestRequest `json:"request"`
	Preconditions rsvpPublicPreconditions    `json:"preconditions"`
}

type rsvpPublicPreconditions struct {
	CurrentGuest    string `json:"currentGuest"`
	EventSafeguards string `json:"eventSafeguards"`
}

type rsvpPreviewAddGuestRequest struct {
	EventID string                `json:"eventId"`
	RSVP    rsvpPreviewGuestDraft `json:"rsvp"`
}

type rsvpPreviewGuestDraft struct {
	Name                  string                        `json:"name,omitempty"`
	Count                 int                           `json:"count"`
	PlusOnes              []remote.NamedPlusOne         `json:"plusOnes"`
	MessageProvided       bool                          `json:"messageProvided"`
	Status                string                        `json:"status"`
	GuestID               *string                       `json:"guestId,omitempty"`
	Timezone              string                        `json:"timezone"`
	QuestionnaireResponse *remote.QuestionnaireResponse `json:"questionnaireResponse,omitempty"`
	ShouldFollowOrgs      bool                          `json:"shouldFollowOrgs"`
	TicketPaid            bool                          `json:"ticketPaid,omitempty"`
}

type rsvpSubmitted struct {
	EventID   string `json:"eventId"`
	Intent    string `json:"intent"`
	Submitted bool   `json:"submitted"`
}

type rsvpPrivateCurrentGuest struct {
	Marker  string
	GuestID string
	Name    *string
	Status  string
	Count   *int
}

type rsvpPreparedRequest struct {
	Mode         string
	Params       remote.AddGuestParams
	CurrentGuest string
}

type rsvpCompatibilityError uint8

const (
	rsvpProtocolError rsvpCompatibilityError = iota + 1
	rsvpStateError
	rsvpQuestionnaireInputError
	rsvpMaybeNotAllowed
	rsvpMaybeInviteRequired
	rsvpWaitlistOnly
	rsvpHostQuestions
)

type rsvpRejection struct {
	kind                 rsvpCompatibilityError
	message              string
	property             string
	questions            []remote.HostQuestion
	questionnaireVersion *int
	missingQuestionIDs   []string
}

func executeRSVPWrite(
	ctx context.Context,
	request Request,
	definition commandDefinition,
	argv []string,
	dependencies Dependencies,
	execution mutationExecution,
	pretty bool,
) Result {
	options, inputError := parseRSVPWriteOptions(
		request,
		definition,
		argv,
		dependencies,
	)
	if inputError != nil {
		return failure(definition.path, 2, *inputError, pretty)
	}
	session, sessionFailure := acquireProtectedMutationSession(
		ctx,
		definition.path,
		dependencies,
		execution,
		pretty,
	)
	if sessionFailure != nil {
		return *sessionFailure
	}
	deviceID, err := randomDeviceID(dependencies.AuthRandom)
	if err != nil {
		return internalFailure(definition.path, pretty)
	}
	client := remote.Client{HTTP: dependencies.HTTP}
	event, err := client.GetEventInfo(
		ctx,
		session.AccessToken,
		deviceID,
		options.EventID,
	)
	if err != nil {
		switch {
		case errors.Is(err, remote.ErrEventNotFound):
			return eventNotFoundFailure(definition.path, pretty)
		case errors.Is(err, remote.ErrUnavailable):
			return rsvpUnavailableFailure(definition.path, pretty)
		default:
			return rsvpProtocolChangedFailure(definition.path, pretty)
		}
	}
	isMaybe := options.Input.Intent == "interested"
	isApply := options.Input.Intent == "apply"
	if isMaybe && event.Safeguards.DisableMaybe.Value {
		return rsvpCompatibilityFailure(definition.path, rsvpRejection{kind: rsvpMaybeNotAllowed}, pretty)
	}
	if isApply {
		if event.Status != nil && *event.Status != "PUBLISHED" {
			rejection := rsvpStateRejection("status", "The event is not open for applications.")
			return rsvpCompatibilityFailure(definition.path, rejection, pretty)
		}
		if options.Input.AddGuest.Timezone == "" {
			options.Input.AddGuest.Timezone = rsvpEventTimezone(event)
		}
	}
	currentGuest, err := client.GetCurrentGuest(
		ctx,
		session.AccessToken,
		deviceID,
		options.EventID,
	)
	if err != nil {
		if errors.Is(err, remote.ErrUnavailable) {
			return rsvpUnavailableFailure(definition.path, pretty)
		}
		return rsvpProtocolChangedFailure(definition.path, pretty)
	}
	privateCurrentGuest, rejection := normalizeRSVPCurrentGuest(currentGuest, isMaybe || isApply)
	if rejection.kind != 0 {
		return rsvpCompatibilityFailure(definition.path, rejection, pretty)
	}
	prepared, rejection := prepareRSVPRequest(
		options.EventID,
		options.Input,
		event,
		privateCurrentGuest,
	)
	if rejection.kind != 0 {
		return rsvpCompatibilityFailure(definition.path, rejection, pretty)
	}
	if execution.DryRun {
		return success(definition.path, rsvpPreview{
			Operation: "addGuest",
			Mode:      prepared.Mode,
			Input:     options.Input.public(),
			Request:   publicRSVPPreviewRequest(prepared.Params),
			Preconditions: rsvpPublicPreconditions{
				CurrentGuest:    prepared.CurrentGuest,
				EventSafeguards: "bound",
			},
		}, pretty)
	}
	if session.UserID == "" {
		return internalFailure(definition.path, pretty)
	}
	clock := time.Now
	if dependencies.Now != nil {
		clock = dependencies.Now
	}
	err = client.AddGuest(
		ctx,
		session.AccessToken,
		deviceID,
		session.UserID,
		clock().UnixMilli(),
		prepared.Params,
	)
	if err != nil {
		if errors.Is(err, remote.ErrUnavailable) {
			return rsvpSubmitUnavailableFailure(definition.path, pretty)
		}
		return rsvpProtocolChangedFailure(definition.path, pretty)
	}
	return success(definition.path, rsvpSubmitted{
		EventID:   options.EventID,
		Intent:    options.Input.Intent,
		Submitted: true,
	}, pretty)
}

func publicRSVPPreviewRequest(params remote.AddGuestParams) rsvpPreviewAddGuestRequest {
	name := params.RSVP.Name
	plusOnes := params.RSVP.PlusOnes
	questionnaire := params.RSVP.QuestionnaireResponse
	if params.RSVP.Status == "MAYBE" {
		// The name came from the private guest read, rather than user input.
		name = ""
	}
	if params.RSVP.Status == "PENDING_APPROVAL" {
		name = "<redacted>"
		plusOnes = make([]remote.NamedPlusOne, len(plusOnes))
		for index := range plusOnes {
			plusOnes[index].Name = "<redacted>"
		}
		if questionnaire != nil {
			questionnaire = &remote.QuestionnaireResponse{
				QuestionnaireVersion: questionnaire.QuestionnaireVersion,
				Answers:              redactedRSVPAnswers(questionnaire.Answers),
			}
		}
	}
	var guestID *string
	if params.RSVP.GuestID != nil {
		redacted := "<redacted>"
		guestID = &redacted
	}
	return rsvpPreviewAddGuestRequest{
		EventID: params.EventID,
		RSVP: rsvpPreviewGuestDraft{
			Name:                  name,
			Count:                 params.RSVP.Count,
			PlusOnes:              plusOnes,
			MessageProvided:       params.RSVP.Message != nil,
			Status:                params.RSVP.Status,
			GuestID:               guestID,
			Timezone:              params.RSVP.Timezone,
			QuestionnaireResponse: questionnaire,
			ShouldFollowOrgs:      params.RSVP.ShouldFollowOrgs,
			TicketPaid:            params.RSVP.TicketPaid,
		},
	}
}

func prepareRSVPRequest(
	eventID string,
	input normalizedRSVPInput,
	event remote.Event,
	currentGuest rsvpPrivateCurrentGuest,
) (rsvpPreparedRequest, rsvpRejection) {
	if rejection := validateRSVPEvent(event.Safeguards, input, currentGuest); rejection.kind != 0 {
		return rsvpPreparedRequest{}, rejection
	}
	mode := "create"
	var guestID *string
	if currentGuest.Marker == "present" {
		mode = "update"
		guestID = &currentGuest.GuestID
	}
	if input.Intent == "interested" {
		if guestID == nil {
			return rsvpPreparedRequest{}, rsvpRejection{kind: rsvpMaybeInviteRequired}
		}
		if currentGuest.Name == nil || strings.TrimSpace(*currentGuest.Name) == "" {
			return rsvpPreparedRequest{}, rsvpRejection{kind: rsvpProtocolError}
		}
		if rejection := validateHostQuestions(event.Safeguards, input.Questionnaire); rejection.kind != 0 {
			return rsvpPreparedRequest{}, rejection
		}
		var questionnaire *remote.QuestionnaireResponse
		if input.Questionnaire != nil {
			questionnaire = &remote.QuestionnaireResponse{
				QuestionnaireVersion: input.Questionnaire.QuestionnaireVersion,
				Answers:              cloneRSVPAnswers(input.Questionnaire.Answers),
			}
		}
		return rsvpPreparedRequest{
			Mode:         mode,
			CurrentGuest: currentGuest.Marker,
			Params: remote.AddGuestParams{
				EventID: eventID,
				RSVP: remote.RSVPDraft{
					Name:                  *currentGuest.Name,
					Count:                 1,
					PlusOnes:              []remote.NamedPlusOne{},
					Status:                "MAYBE",
					GuestID:               guestID,
					Timezone:              rsvpEventTimezone(event),
					QuestionnaireResponse: questionnaire,
				},
			},
		}, rsvpRejection{}
	}
	product := input.AddGuest
	plusOnes := make([]remote.NamedPlusOne, len(product.PlusOnes))
	for index, name := range product.PlusOnes {
		plusOnes[index] = remote.NamedPlusOne{Name: name}
	}
	var questionnaire *remote.QuestionnaireResponse
	if product.QuestionnaireResponse != nil {
		questionnaire = &remote.QuestionnaireResponse{
			QuestionnaireVersion: product.QuestionnaireResponse.QuestionnaireVersion,
			Answers:              cloneRSVPAnswers(product.QuestionnaireResponse.Answers),
		}
	}
	status := "GOING"
	switch input.Intent {
	case "not-going":
		status = "DECLINED"
	case "apply":
		status = "PENDING_APPROVAL"
	}
	params := remote.AddGuestParams{
		EventID: eventID,
		RSVP: remote.RSVPDraft{
			Name:                  product.DisplayName,
			Count:                 product.PartySize,
			PlusOnes:              plusOnes,
			Message:               product.Message,
			Status:                status,
			GuestID:               guestID,
			Timezone:              product.Timezone,
			QuestionnaireResponse: questionnaire,
			ShouldFollowOrgs:      false,
			TicketPaid:            honorSystemSuggestion(event.Safeguards.Ticketing) && status == "GOING",
		},
	}
	return rsvpPreparedRequest{
		Mode:         mode,
		Params:       params,
		CurrentGuest: currentGuest.Marker,
	}, rsvpRejection{}
}

func normalizeRSVPCurrentGuest(
	current remote.CurrentGuest,
	skipCount bool,
) (rsvpPrivateCurrentGuest, rsvpRejection) {
	if !current.Present {
		return rsvpPrivateCurrentGuest{Marker: "absent"}, rsvpRejection{}
	}
	snapshot := rsvpPrivateCurrentGuest{
		Marker:  "present",
		GuestID: current.ID,
		Name:    current.Name,
		Status:  current.Status,
	}
	if strings.TrimSpace(current.ID) == "" || current.Status == "" {
		return snapshot, rsvpRejection{kind: rsvpProtocolError}
	}
	if skipCount {
		// Neither Maybe nor an application uses the prior attendance count.
		return snapshot, rsvpRejection{}
	}
	if current.Count == nil ||
		*current.Count < 0 ||
		math.Trunc(*current.Count) != *current.Count ||
		*current.Count > float64(maxInt()) {
		return snapshot, rsvpRejection{kind: rsvpProtocolError}
	}
	count := int(*current.Count)
	snapshot.Count = &count
	return snapshot, rsvpRejection{}
}

func maxInt() int {
	return int(^uint(0) >> 1)
}

func validateRSVPEvent(
	event remote.EventSafeguards,
	input normalizedRSVPInput,
	current rsvpPrivateCurrentGuest,
) rsvpRejection {
	if event.RSVPsEnabled.State != remote.FieldValue ||
		event.AtCapacity.State != remote.FieldValue ||
		event.PlusOneNamesRequired.State != remote.FieldValue ||
		event.QuestionnaireVersions.State == remote.FieldAbsent ||
		event.MaxCountPerGuest.State == remote.FieldNull ||
		event.RemainingCapacity.State == remote.FieldNull {
		return rsvpRejection{kind: rsvpProtocolError}
	}
	if event.MaxCountPerGuest.State == remote.FieldValue &&
		event.MaxCountPerGuest.Value < 1 {
		return rsvpRejection{kind: rsvpProtocolError}
	}
	if event.GuestAction.State != remote.FieldAbsent &&
		(event.GuestAction.State != remote.FieldValue ||
			event.GuestAction.Value != "RSVP" &&
				event.GuestAction.Value != "APPLY") {
		return rsvpRejection{kind: rsvpProtocolError}
	}
	if event.Password.State == remote.FieldNull ||
		event.PasswordProtected.State == remote.FieldNull ||
		event.QuestionnaireEnabled.State == remote.FieldNull {
		return rsvpRejection{kind: rsvpProtocolError}
	}
	if !event.RSVPsEnabled.Value {
		return rsvpStateRejection("rsvpsEnabled", "The event has rsvpsEnabled turned off.")
	}
	isApply := input.Intent == "apply"
	requiresApplication := event.GuestAction.Value == "APPLY"
	if isApply && !requiresApplication {
		return rsvpStateRejection("guestAction", "This event does not accept applications. Use rsvp set for a direct RSVP.")
	}
	if requiresApplication && !isApply {
		return rsvpStateRejection("guestAction", "The event guestAction does not support a direct RSVP. Use rsvp apply.")
	}
	if rejection := rsvpTicketingRejection(event.Ticketing, input.Intent); rejection.kind != 0 {
		return rejection
	}
	if event.Password.State == remote.FieldValue {
		return rsvpStateRejection("password", "The event is password protected.")
	}
	if event.PasswordProtected.State == remote.FieldValue {
		return rsvpStateRejection("passwordProtected", "The event is password protected.")
	}
	if rejection := rsvpWaitlistRejection(event, input.Intent, current); rejection.kind != 0 {
		return rejection
	}
	if input.Intent == "interested" {
		// Invite presence is checked after this snapshot. Host questions are
		// validated only once an existing guest can submit Maybe.
		return rsvpRejection{}
	}
	product := input.AddGuest
	if event.MaxCountPerGuest.State == remote.FieldValue &&
		product.PartySize > event.MaxCountPerGuest.Value {
		return rsvpStateRejection("maxCountPerGuest", "The party is larger than maxCountPerGuest.")
	}
	if isApply {
		return validateApplication(event, current, product.QuestionnaireResponse)
	}
	if event.MaxCapacity.State == remote.FieldValue &&
		event.RemainingCapacity.State != remote.FieldValue {
		return rsvpStateRejection("remainingCapacity", "The event has maxCapacity without remainingCapacity.")
	}
	if input.Intent == "going" {
		if event.AtCapacity.Value {
			return rsvpStateRejection("atCapacity", "The event is at capacity.")
		}
		currentCapacityCount := 0
		if current.Marker == "present" &&
			(current.Status == "GOING" || current.Status == "APPROVED") {
			currentCapacityCount = *current.Count
		}
		additionalCount := max(0, product.PartySize-currentCapacityCount)
		if event.RemainingCapacity.State == remote.FieldValue &&
			additionalCount > event.RemainingCapacity.Value {
			return rsvpStateRejection("remainingCapacity", "The event does not have enough remainingCapacity.")
		}
		if rejection := validateHostQuestions(event, product.QuestionnaireResponse); rejection.kind != 0 {
			return rejection
		}
	}
	return rsvpRejection{}
}

func validateApplication(
	event remote.EventSafeguards,
	current rsvpPrivateCurrentGuest,
	response *questionnaireInput,
) rsvpRejection {
	switch current.Status {
	case "", "READY_TO_SEND", "SENDING", "SEND_ERROR", "DELIVERY_ERROR", "SENT", "INTERESTED", "WITHDRAWN":
		// A new application can reuse an invite, interest or withdrawn record.
	default:
		return rsvpStateRejection("currentGuest", "The current guest status does not allow a new application.")
	}
	if event.HostQuestionsState == remote.HostQuestionsUnreadable ||
		event.QuestionnaireEnabled.Value && event.HostQuestionsState != remote.HostQuestionsListed {
		return rsvpStateRejection("questionnaireVersions", "The event questionnaire cannot be verified.")
	}
	rejection := validateHostQuestions(event, response)
	if rejection.kind == rsvpHostQuestions {
		version := event.QuestionnaireVersions.Length - 1
		rejection.questionnaireVersion = &version
		rejection.message = "Required host answers are missing. Complete the application questionnaire."
		for _, question := range event.HostQuestions {
			if question.Required && (response == nil || strings.TrimSpace(response.Answers[question.ID]) == "") {
				rejection.missingQuestionIDs = append(rejection.missingQuestionIDs, question.ID)
			}
		}
	}
	return rejection
}

func rsvpEventTimezone(event remote.Event) string {
	if event.Timezone != nil && *event.Timezone != "" && validRSVPTimezone(*event.Timezone) {
		return *event.Timezone
	}
	return "UTC"
}

func rsvpWaitlistRejection(
	event remote.EventSafeguards,
	intent string,
	current rsvpPrivateCurrentGuest,
) rsvpRejection {
	waitlistOffered := event.EnableWaitlist.State == remote.FieldValue &&
		event.EnableWaitlist.Value &&
		(event.AtCapacity.State == remote.FieldValue && event.AtCapacity.Value ||
			event.WaitlistGuestCount.State == remote.FieldValue &&
				event.WaitlistGuestCount.Value > 0)
	if !waitlistOffered || current.Status == "GOING" {
		return rsvpRejection{}
	}
	if intent != "going" && intent != "not-going" && intent != "interested" {
		return rsvpRejection{}
	}
	return rsvpRejection{
		kind:    rsvpWaitlistOnly,
		message: "This event is full and only offers a waitlist. Going and declining are not available.",
	}
}

func validateHostQuestions(
	event remote.EventSafeguards,
	response *questionnaireInput,
) rsvpRejection {
	listed := event.HostQuestionsState == remote.HostQuestionsListed &&
		len(event.HostQuestions) > 0
	unreadable := event.HostQuestionsState == remote.HostQuestionsUnreadable ||
		event.QuestionnaireEnabled.State == remote.FieldValue &&
			event.QuestionnaireEnabled.Value &&
			(event.QuestionnaireVersions.State != remote.FieldValue ||
				event.QuestionnaireVersions.Length == 0 ||
				event.HostQuestionsState != remote.HostQuestionsListed)
	if !listed && !unreadable {
		if response != nil {
			return rsvpRejection{kind: rsvpQuestionnaireInputError}
		}
		return rsvpRejection{}
	}
	if event.QuestionnaireVersions.State != remote.FieldValue ||
		event.QuestionnaireVersions.Length == 0 {
		return rsvpStateRejection("questionnaireVersions", "The event questionnaireVersions are unavailable.")
	}
	requiredMissing := listed && hostAnswersMissing(event.HostQuestions, response)
	if response == nil {
		if listed && !hostQuestionsRequireAnswers(event.HostQuestions) {
			return rsvpRejection{}
		}
		return rsvpRejection{
			kind:      rsvpHostQuestions,
			message:   "The host requires answers before this RSVP.",
			questions: cloneHostQuestions(event.HostQuestions),
		}
	}
	if response.QuestionnaireVersion != event.QuestionnaireVersions.Length-1 {
		return rsvpRejection{kind: rsvpQuestionnaireInputError}
	}
	if requiredMissing || listed && !hostAnswersAllowed(event.HostQuestions, response) {
		if requiredMissing {
			return rsvpRejection{
				kind:      rsvpHostQuestions,
				message:   "The host requires answers before this RSVP.",
				questions: cloneHostQuestions(event.HostQuestions),
			}
		}
		return rsvpRejection{kind: rsvpQuestionnaireInputError}
	}
	return rsvpRejection{}
}

func hostQuestionsRequireAnswers(questions []remote.HostQuestion) bool {
	for _, question := range questions {
		if question.Required {
			return true
		}
	}
	return false
}

func hostAnswersMissing(
	questions []remote.HostQuestion,
	response *questionnaireInput,
) bool {
	if !hostQuestionsRequireAnswers(questions) {
		return false
	}
	if response == nil {
		return true
	}
	for _, question := range questions {
		if !question.Required {
			continue
		}
		if strings.TrimSpace(response.Answers[question.ID]) == "" {
			return true
		}
	}
	return false
}

func hostAnswersAllowed(
	questions []remote.HostQuestion,
	response *questionnaireInput,
) bool {
	if response == nil {
		return true
	}
	known := map[string]remote.HostQuestion{}
	for _, question := range questions {
		known[question.ID] = question
	}
	for id, answer := range response.Answers {
		question, ok := known[id]
		if !ok {
			return false
		}
		if hostQuestionSelect(question) && !slicesContains(question.Options, answer) {
			return false
		}
	}
	return true
}

func hostQuestionSelect(question remote.HostQuestion) bool {
	switch strings.ToLower(question.Type) {
	case "select", "dropdown":
		return len(question.Options) > 0
	default:
		return false
	}
}

func slicesContains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func cloneHostQuestions(source []remote.HostQuestion) []remote.HostQuestion {
	if len(source) == 0 {
		return nil
	}
	cloned := make([]remote.HostQuestion, len(source))
	copy(cloned, source)
	return cloned
}

func honorSystemSuggestion(ticketing remote.TicketingField) bool {
	return ticketing.State == remote.FieldValue &&
		ticketing.Class == remote.TicketingOptionalChipIn
}

func rsvpTicketingRejection(
	ticketing remote.TicketingField,
	intent string,
) rsvpRejection {
	switch ticketing.Class {
	case "", remote.TicketingOptionalChipIn:
		return rsvpRejection{}
	case remote.TicketingRequiredChipIn:
		if intent == "going" || intent == "apply" {
			return rsvpStateRejection("ticketing", "The event requires a chip-in payment.")
		}
		return rsvpRejection{}
	default:
		return rsvpStateRejection("ticketing", "The event uses ticketing.")
	}
}

func rsvpStateRejection(property, message string) rsvpRejection {
	return rsvpRejection{
		kind:     rsvpStateError,
		message:  message,
		property: property,
	}
}

func cloneRSVPAnswers(source map[string]string) map[string]string {
	result := make(map[string]string, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

func redactedRSVPAnswers(source map[string]string) map[string]string {
	result := make(map[string]string, len(source))
	for key := range source {
		result[key] = "<redacted>"
	}
	return result
}

func rsvpCompatibilityFailure(
	command string,
	rejection rsvpRejection,
	pretty bool,
) Result {
	switch rejection.kind {
	case rsvpMaybeNotAllowed:
		return rsvpMaybeConflict(command, "MAYBE_NOT_ALLOWED", "The host has disabled Maybe for this event.", pretty)
	case rsvpMaybeInviteRequired:
		return rsvpMaybeConflict(command, "MAYBE_INVITE_REQUIRED", "Maybe requires an existing guest record for this event.", pretty)
	case rsvpWaitlistOnly:
		return rsvpMaybeConflict(command, "RSVP_WAITLIST_ONLY", rejection.message, pretty)
	case rsvpHostQuestions:
		return rsvpHostQuestionsFailure(command, rejection, pretty)
	case rsvpStateError:
		details := map[string]any{}
		if rejection.property != "" {
			details["property"] = rejection.property
		}
		result := failure(command, 6, errorBody{
			Type:      "state.conflict",
			Code:      "RSVP_EVENT_UNSUPPORTED",
			Message:   rejection.message,
			Retryable: false,
			Details:   details,
		}, pretty)
		result.Stderr = "partiful: " + rejection.message + "\n"
		return result
	case rsvpQuestionnaireInputError:
		return failure(command, 2, errorBody{
			Type:      "input.invalid",
			Code:      "QUESTIONNAIRE_RESPONSE_INVALID",
			Message:   "Questionnaire response does not match the event.",
			Retryable: false,
			Details:   map[string]any{},
		}, pretty)
	default:
		return rsvpProtocolChangedFailure(command, pretty)
	}
}

func rsvpHostQuestionsFailure(command string, rejection rsvpRejection, pretty bool) Result {
	questions := make([]map[string]any, 0, len(rejection.questions))
	for _, question := range rejection.questions {
		item := map[string]any{
			"id":       question.ID,
			"prompt":   question.Prompt,
			"required": question.Required,
		}
		if question.Type != "" {
			item["type"] = question.Type
		}
		if len(question.Options) > 0 {
			item["options"] = question.Options
		}
		questions = append(questions, item)
	}
	details := map[string]any{"questions": questions}
	if rejection.questionnaireVersion != nil {
		details["questionnaireVersion"] = *rejection.questionnaireVersion
		details["missingQuestionIds"] = rejection.missingQuestionIDs
	}
	result := failure(command, 6, errorBody{
		Type:      "state.conflict",
		Code:      "RSVP_HOST_QUESTIONS_REQUIRED",
		Message:   rejection.message,
		Retryable: false,
		Details:   details,
	}, pretty)
	result.Stderr = "partiful: " + rejection.message + "\n"
	return result
}

func rsvpMaybeConflict(command, code, message string, pretty bool) Result {
	result := failure(command, 6, errorBody{
		Type:      "state.conflict",
		Code:      code,
		Message:   message,
		Retryable: false,
		Details:   map[string]any{},
	}, pretty)
	result.Stderr = "partiful: " + message + "\n"
	return result
}

func rsvpSubmitUnavailableFailure(command string, pretty bool) Result {
	result := failure(command, 8, errorBody{
		Type:      "remote.unavailable",
		Code:      "RSVP_SUBMISSION_UNCERTAIN",
		Message:   "RSVP submission could not be confirmed. Inspect remote state before another attempt.",
		Retryable: false,
		Details:   map[string]any{},
	}, pretty)
	result.Stderr = "partiful: RSVP submission uncertain\n"
	return result
}
