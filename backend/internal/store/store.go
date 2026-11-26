package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
)

var (
	ErrNotFound       = errors.New("not found")
	ErrDuplicateEmail = errors.New("email is already in this event")
	ErrEventLocked    = errors.New("event is not in the state this change needs")
	ErrEventFull      = fmt.Errorf("event already has %d participants", models.MaxParticipants)
	// ErrConflict means someone else changed the event at the same time. Retry.
	ErrConflict = errors.New("event changed while saving; try again")
)

// Client is the part of the DynamoDB API the store uses.
type Client interface {
	GetItem(context.Context, *dynamodb.GetItemInput, ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error)
	PutItem(context.Context, *dynamodb.PutItemInput, ...func(*dynamodb.Options)) (*dynamodb.PutItemOutput, error)
	UpdateItem(context.Context, *dynamodb.UpdateItemInput, ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error)
	DeleteItem(context.Context, *dynamodb.DeleteItemInput, ...func(*dynamodb.Options)) (*dynamodb.DeleteItemOutput, error)
	Query(context.Context, *dynamodb.QueryInput, ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error)
	TransactWriteItems(context.Context, *dynamodb.TransactWriteItemsInput, ...func(*dynamodb.Options)) (*dynamodb.TransactWriteItemsOutput, error)
	BatchWriteItem(context.Context, *dynamodb.BatchWriteItemInput, ...func(*dynamodb.Options)) (*dynamodb.BatchWriteItemOutput, error)
}

type Store struct {
	db    Client
	table *string
	Now   func() time.Time
}

func New(db Client, table string) *Store {
	return &Store{db: db, table: aws.String(table), Now: time.Now}
}

type av = types.AttributeValue

func str(s string) *types.AttributeValueMemberS { return &types.AttributeValueMemberS{Value: s} }

func num(n int64) *types.AttributeValueMemberN {
	return &types.AttributeValueMemberN{Value: strconv.FormatInt(n, 10)}
}

func key(pk, sk string) map[string]av { return map[string]av{AttrPK: str(pk), AttrSK: str(sk)} }

// item marshals v and adds its keys.
func item(pk, sk string, v any, extra map[string]av) (map[string]av, error) {
	m, err := attributevalue.MarshalMap(v)
	if err != nil {
		return nil, err
	}
	m[AttrPK], m[AttrSK] = str(pk), str(sk)
	for k, val := range extra {
		m[k] = val
	}
	return m, nil
}

func conditionFailed(err error) bool {
	var ccf *types.ConditionalCheckFailedException
	return errors.As(err, &ccf)
}

// cancelReasons returns which transaction items failed their condition, or nil
// if the transaction failed for another reason.
func cancelReasons(err error) []bool {
	var tce *types.TransactionCanceledException
	if !errors.As(err, &tce) {
		return nil
	}
	failed := make([]bool, len(tce.CancellationReasons))
	any := false
	for i, r := range tce.CancellationReasons {
		failed[i] = aws.ToString(r.Code) == "ConditionalCheckFailed"
		any = any || failed[i]
	}
	if !any {
		return nil
	}
	return failed
}

func (s *Store) get(ctx context.Context, pk, sk string, out any) error {
	res, err := s.db.GetItem(ctx, &dynamodb.GetItemInput{TableName: s.table, Key: key(pk, sk), ConsistentRead: aws.Bool(true)})
	if err != nil {
		return err
	}
	if res.Item == nil {
		return ErrNotFound
	}
	return attributevalue.UnmarshalMap(res.Item, out)
}

func (s *Store) queryPrefix(ctx context.Context, pk, prefix string, out any) error {
	in := &dynamodb.QueryInput{
		TableName:                 s.table,
		KeyConditionExpression:    aws.String("PK = :pk AND begins_with(SK, :prefix)"),
		ExpressionAttributeValues: map[string]av{":pk": str(pk), ":prefix": str(prefix)},
		ConsistentRead:            aws.Bool(true),
	}
	return s.queryAll(ctx, in, out)
}

func (s *Store) queryAll(ctx context.Context, in *dynamodb.QueryInput, out any) error {
	var items []map[string]av
	for {
		res, err := s.db.Query(ctx, in)
		if err != nil {
			return err
		}
		items = append(items, res.Items...)
		if res.LastEvaluatedKey == nil {
			break
		}
		in.ExclusiveStartKey = res.LastEvaluatedKey
	}
	return attributevalue.UnmarshalListOfMaps(items, out)
}

// expired is true when a ttl (Unix seconds) has passed. DynamoDB deletes
// expired items late, so every read checks it too.
func (s *Store) expired(ttl int64) bool { return ttl <= s.Now().Unix() }

// --- hosts ---

// PutHost saves the host profile at sign-in. A name only fills in a missing
// one, so a name the host chose (SetHostName) isn't replaced by Google's on
// the next sign-in, and an email sign-in (no name) keeps the saved one.
func (s *Store) PutHost(ctx context.Context, h models.Host) error {
	set := "SET hostId = :id, email = :email, provider = :provider"
	values := map[string]av{":id": str(h.ID), ":email": str(h.Email), ":provider": str(h.Provider)}
	if h.Name != "" {
		set += ", #name = if_not_exists(#name, :name)"
		values[":name"] = str(h.Name)
	}
	in := &dynamodb.UpdateItemInput{
		TableName:                 s.table,
		Key:                       key(HostPK(h.ID), SKProfile),
		UpdateExpression:          aws.String(set),
		ExpressionAttributeValues: values,
	}
	if h.Name != "" {
		in.ExpressionAttributeNames = map[string]string{"#name": "name"}
	}
	_, err := s.db.UpdateItem(ctx, in)
	return err
}

// SetHostName sets the name guests see for this host. The profile must exist
// (every sign-in saves it).
func (s *Store) SetHostName(ctx context.Context, hostID, name string) (models.Host, error) {
	res, err := s.db.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:                 s.table,
		Key:                       key(HostPK(hostID), SKProfile),
		UpdateExpression:          aws.String("SET #name = :name"),
		ConditionExpression:       aws.String("attribute_exists(hostId)"),
		ExpressionAttributeNames:  map[string]string{"#name": "name"},
		ExpressionAttributeValues: map[string]av{":name": str(name)},
		ReturnValues:              types.ReturnValueAllNew,
	})
	var h models.Host
	if conditionFailed(err) {
		return h, ErrNotFound
	}
	if err != nil {
		return h, err
	}
	err = attributevalue.UnmarshalMap(res.Attributes, &h)
	return h, err
}

func (s *Store) GetHost(ctx context.Context, hostID string) (models.Host, error) {
	var h models.Host
	err := s.get(ctx, HostPK(hostID), SKProfile, &h)
	return h, err
}

// --- events ---

func (s *Store) CreateEvent(ctx context.Context, ev models.Event) error {
	it, err := item(EventPK(ev.ID), SKMeta, ev, map[string]av{
		AttrGSI1PK: str(HostPK(ev.HostID)),
		AttrGSI1SK: str(EventGSI1SK(ev.CreatedAt)),
	})
	if err != nil {
		return err
	}
	_, err = s.db.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: s.table, Item: it, ConditionExpression: aws.String("attribute_not_exists(PK)"),
	})
	return err
}

func (s *Store) GetEvent(ctx context.Context, eventID string) (models.Event, error) {
	var ev models.Event
	err := s.get(ctx, EventPK(eventID), SKMeta, &ev)
	return ev, err
}

// UpdateEventDetails saves the named attributes of ev (its stored names, like
// "date" or "callUrl"). An attribute that marshals to nothing, such as a
// cleared optional string, is removed. Status, pairs and version are never
// touched, so this can't race a draw. It returns the event as saved.
func (s *Store) UpdateEventDetails(ctx context.Context, ev models.Event, attrs []string) (models.Event, error) {
	m, err := attributevalue.MarshalMap(ev)
	if err != nil {
		return models.Event{}, err
	}
	names := map[string]string{"#host": "hostId"}
	values := map[string]av{":host": str(ev.HostID)}
	var sets, removes []string
	for i, a := range attrs {
		n := fmt.Sprintf("#a%d", i)
		names[n] = a
		if v, ok := m[a]; ok {
			values[":a"+strconv.Itoa(i)] = v
			sets = append(sets, n+" = :a"+strconv.Itoa(i))
		} else {
			removes = append(removes, n)
		}
	}
	var update string
	if len(sets) > 0 {
		update = "SET " + strings.Join(sets, ", ")
	}
	if len(removes) > 0 {
		update += " REMOVE " + strings.Join(removes, ", ")
	}
	res, err := s.db.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:                 s.table,
		Key:                       key(EventPK(ev.ID), SKMeta),
		UpdateExpression:          aws.String(strings.TrimSpace(update)),
		ConditionExpression:       aws.String("attribute_exists(PK) AND #host = :host"),
		ExpressionAttributeNames:  names,
		ExpressionAttributeValues: values,
		ReturnValues:              types.ReturnValueAllNew,
	})
	if conditionFailed(err) {
		return models.Event{}, ErrNotFound
	}
	if err != nil {
		return models.Event{}, err
	}
	var out models.Event
	err = attributevalue.UnmarshalMap(res.Attributes, &out)
	return out, err
}

// ListEvents returns the host's events, newest first.
func (s *Store) ListEvents(ctx context.Context, hostID string) ([]models.Event, error) {
	evs := []models.Event{}
	err := s.queryAll(ctx, &dynamodb.QueryInput{
		TableName:                 s.table,
		IndexName:                 aws.String(IndexGSI1),
		KeyConditionExpression:    aws.String("GSI1PK = :pk"),
		ExpressionAttributeValues: map[string]av{":pk": str(HostPK(hostID))},
		ScanIndexForward:          aws.Bool(false),
	}, &evs)
	return evs, err
}

// DeleteEvent removes an event and everything filed under it: participants,
// their emails, messages, wishes and video records, plus each guest's invite
// link. The links go first, so guests are locked out at once, and the event
// itself goes last, so a failure part way leaves it listed for the host to
// delete again. Video files in S3 are the caller's to delete.
func (s *Store) DeleteEvent(ctx context.Context, eventID string) error {
	var items []struct {
		PK        string `dynamodbav:"PK"`
		SK        string `dynamodbav:"SK"`
		TokenHash string `dynamodbav:"tokenHash"`
	}
	err := s.queryAll(ctx, &dynamodb.QueryInput{
		TableName:                 s.table,
		KeyConditionExpression:    aws.String("PK = :pk"),
		ExpressionAttributeValues: map[string]av{":pk": str(EventPK(eventID))},
		ProjectionExpression:      aws.String("PK, SK, tokenHash"),
		ConsistentRead:            aws.Bool(true),
	}, &items)
	if err != nil {
		return err
	}
	if len(items) == 0 {
		return ErrNotFound
	}
	var links, rest []map[string]av
	var meta map[string]av
	for _, it := range items {
		if strings.HasPrefix(it.SK, PrefixParticipant) && it.TokenHash != "" {
			links = append(links, key(TokenPKForHash(it.TokenHash), SKToken))
		}
		if it.SK == SKMeta {
			meta = key(it.PK, it.SK)
		} else {
			rest = append(rest, key(it.PK, it.SK))
		}
	}
	for _, keys := range [][]map[string]av{links, rest} {
		if err := s.deleteKeys(ctx, keys); err != nil {
			return err
		}
	}
	if meta == nil {
		return nil
	}
	return s.deleteKeys(ctx, []map[string]av{meta})
}

// deleteKeys deletes items 25 at a time (BatchWriteItem's limit), retrying
// any that DynamoDB hands back unprocessed.
func (s *Store) deleteKeys(ctx context.Context, keys []map[string]av) error {
	for start := 0; start < len(keys); start += 25 {
		batch := keys[start:min(start+25, len(keys))]
		reqs := make([]types.WriteRequest, len(batch))
		for i, k := range batch {
			reqs[i] = types.WriteRequest{DeleteRequest: &types.DeleteRequest{Key: k}}
		}
		pending := map[string][]types.WriteRequest{aws.ToString(s.table): reqs}
		for attempt := 0; len(pending) > 0; attempt++ {
			if attempt == 8 {
				return errors.New("delete event: DynamoDB kept items unprocessed")
			}
			if attempt > 0 {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(time.Duration(50<<attempt) * time.Millisecond):
				}
			}
			res, err := s.db.BatchWriteItem(ctx, &dynamodb.BatchWriteItemInput{RequestItems: pending})
			if err != nil {
				return err
			}
			pending = res.UnprocessedItems
		}
	}
	return nil
}

// --- participants ---

func (s *Store) GetParticipant(ctx context.Context, eventID, participantID string) (models.Participant, error) {
	var p models.Participant
	err := s.get(ctx, EventPK(eventID), ParticipantSK(participantID), &p)
	return p, err
}

func (s *Store) ListParticipants(ctx context.Context, eventID string) ([]models.Participant, error) {
	ps := []models.Participant{}
	err := s.queryPrefix(ctx, EventPK(eventID), PrefixParticipant, &ps)
	return ps, err
}

func (s *Store) participantWrites(p models.Participant) ([]types.TransactWriteItem, error) {
	it, err := item(EventPK(p.EventID), ParticipantSK(p.ID), p, nil)
	if err != nil {
		return nil, err
	}
	return []types.TransactWriteItem{
		{Put: &types.Put{TableName: s.table, Item: it, ConditionExpression: aws.String("attribute_not_exists(PK)")}},
		{Put: &types.Put{
			TableName:           s.table,
			Item:                map[string]av{AttrPK: str(EventPK(p.EventID)), AttrSK: str(EmailSK(p.Email)), "participantId": str(p.ID)},
			ConditionExpression: aws.String("attribute_not_exists(PK)"),
		}},
	}, nil
}

func (s *Store) participantDeletes(p models.Participant) []types.TransactWriteItem {
	writes := []types.TransactWriteItem{
		{Delete: &types.Delete{TableName: s.table, Key: key(EventPK(p.EventID), ParticipantSK(p.ID)), ConditionExpression: aws.String("attribute_exists(PK)")}},
		{Delete: &types.Delete{TableName: s.table, Key: key(EventPK(p.EventID), EmailSK(p.Email))}},
	}
	if p.TokenHash != "" {
		writes = append(writes, types.TransactWriteItem{Delete: &types.Delete{TableName: s.table, Key: key(TokenPKForHash(p.TokenHash), SKToken)}})
	}
	return writes
}

// AddParticipant adds someone to a draft event.
func (s *Store) AddParticipant(ctx context.Context, p models.Participant) error {
	writes, err := s.participantWrites(p)
	if err != nil {
		return err
	}
	writes = append(writes, types.TransactWriteItem{Update: &types.Update{
		TableName:                s.table,
		Key:                      key(EventPK(p.EventID), SKMeta),
		UpdateExpression:         aws.String("SET participantCount = participantCount + :one, version = version + :one"),
		ConditionExpression:      aws.String("#status = :draft AND participantCount < :max"),
		ExpressionAttributeNames: map[string]string{"#status": "status"},
		ExpressionAttributeValues: map[string]av{
			":one": num(1), ":draft": str(models.StatusDraft), ":max": num(models.MaxParticipants),
		},
	}})
	_, err = s.db.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{TransactItems: writes})
	failed := cancelReasons(err)
	switch {
	case failed == nil:
		return err
	case failed[1]:
		return ErrDuplicateEmail
	case failed[2]:
		ev, getErr := s.GetEvent(ctx, p.EventID)
		if getErr != nil {
			return getErr
		}
		if ev.Status != models.StatusDraft {
			return ErrEventLocked
		}
		return ErrEventFull
	default:
		return ErrConflict
	}
}

// RemoveParticipant removes someone from a draft event, with their email guard and invite token.
func (s *Store) RemoveParticipant(ctx context.Context, p models.Participant) error {
	writes := s.participantDeletes(p)
	writes = append(writes, types.TransactWriteItem{Update: &types.Update{
		TableName:                 s.table,
		Key:                       key(EventPK(p.EventID), SKMeta),
		UpdateExpression:          aws.String("SET participantCount = participantCount - :one, version = version + :one"),
		ConditionExpression:       aws.String("#status = :draft"),
		ExpressionAttributeNames:  map[string]string{"#status": "status"},
		ExpressionAttributeValues: map[string]av{":one": num(1), ":draft": str(models.StatusDraft)},
	}})
	_, err := s.db.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{TransactItems: writes})
	failed := cancelReasons(err)
	switch {
	case failed == nil:
		return err
	case failed[0]:
		return ErrNotFound
	case failed[len(failed)-1]:
		return ErrEventLocked
	default:
		return ErrConflict
	}
}

type Pair struct{ SanteeID, SantaID string }

// DrawCommit saves the draw in one transaction. Event is the event as it was
// read; the save fails with ErrConflict if it changed since (someone joined or
// left, or another draw got there first). Names are drawn once: after that
// nobody can be added or removed, so the pairs never change.
type DrawCommit struct {
	Event      models.Event
	Pairs      map[string]Pair // every participant's santee and santa
	AssignedAt string
}

func (s *Store) CommitDraw(ctx context.Context, c DrawCommit) error {
	ev := c.Event
	set := "SET version = :next, #status = :assigned, assignedAt = :at, drawEmailsPending = :yes"
	values := map[string]av{
		":v": num(int64(ev.Version)), ":next": num(int64(ev.Version + 1)),
		":from": str(ev.Status), ":assigned": str(models.StatusAssigned), ":at": str(c.AssignedAt),
		":yes": &types.AttributeValueMemberBOOL{Value: true},
	}
	writes := []types.TransactWriteItem{{Update: &types.Update{
		TableName:                 s.table,
		Key:                       key(EventPK(ev.ID), SKMeta),
		UpdateExpression:          aws.String(set),
		ConditionExpression:       aws.String("version = :v AND #status = :from"),
		ExpressionAttributeNames:  map[string]string{"#status": "status"},
		ExpressionAttributeValues: values,
	}}}

	for pid, pair := range c.Pairs {
		writes = append(writes, types.TransactWriteItem{Update: &types.Update{
			TableName:                 s.table,
			Key:                       key(EventPK(ev.ID), ParticipantSK(pid)),
			UpdateExpression:          aws.String("SET santeeId = :santee, santaId = :santa"),
			ConditionExpression:       aws.String("attribute_exists(PK)"),
			ExpressionAttributeValues: map[string]av{":santee": str(pair.SanteeID), ":santa": str(pair.SantaID)},
		}})
	}
	if len(writes) > 100 {
		return fmt.Errorf("draw needs %d writes, over the 100-item transaction limit", len(writes))
	}

	_, err := s.db.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{TransactItems: writes})
	if cancelReasons(err) != nil {
		return ErrConflict
	}
	return err
}

// --- invite tokens ---

type inviteToken struct {
	EventID       string `dynamodbav:"eventId"`
	ParticipantID string `dynamodbav:"participantId"`
	TTL           int64  `dynamodbav:"ttl"`
}

// RotateInvite stores a new invite token for p and deletes the old one, so the old link stops working.
func (s *Store) RotateInvite(ctx context.Context, p models.Participant, rawToken string, expires time.Time) error {
	tok, err := item(TokenPK(rawToken), SKToken, inviteToken{p.EventID, p.ID, expires.Unix()}, nil)
	if err != nil {
		return err
	}
	writes := []types.TransactWriteItem{{Put: &types.Put{TableName: s.table, Item: tok}}}
	if p.TokenHash != "" {
		writes = append(writes, types.TransactWriteItem{Delete: &types.Delete{TableName: s.table, Key: key(TokenPKForHash(p.TokenHash), SKToken)}})
	}
	writes = append(writes, types.TransactWriteItem{Update: &types.Update{
		TableName:           s.table,
		Key:                 key(EventPK(p.EventID), ParticipantSK(p.ID)),
		UpdateExpression:    aws.String("SET tokenHash = :hash, invitedAt = :at"),
		ConditionExpression: aws.String("attribute_exists(PK) AND (attribute_not_exists(tokenHash) OR tokenHash = :old)"),
		ExpressionAttributeValues: map[string]av{
			":hash": str(HashToken(rawToken)), ":at": str(s.Now().UTC().Format(time.RFC3339)), ":old": str(p.TokenHash),
		},
	}})
	_, err = s.db.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{TransactItems: writes})
	if cancelReasons(err) != nil {
		// Either the participant is gone, or another invite replaced their token first.
		if _, getErr := s.GetParticipant(ctx, p.EventID, p.ID); errors.Is(getErr, ErrNotFound) {
			return ErrNotFound
		}
		return ErrConflict
	}
	return err
}

// LookupInvite returns who an invite token belongs to.
func (s *Store) LookupInvite(ctx context.Context, rawToken string) (eventID, participantID string, err error) {
	var tok inviteToken
	if err := s.get(ctx, TokenPK(rawToken), SKToken, &tok); err != nil {
		return "", "", err
	}
	if s.expired(tok.TTL) {
		return "", "", ErrNotFound
	}
	return tok.EventID, tok.ParticipantID, nil
}

// RenameParticipantByEmail renames whoever has this email in the event, but
// only if their name is still `from`, so a name chosen for that one event
// stays. Reports whether it renamed anyone.
func (s *Store) RenameParticipantByEmail(ctx context.Context, eventID, email, from, to string) (bool, error) {
	var ref struct {
		ParticipantID string `dynamodbav:"participantId"`
	}
	if err := s.get(ctx, EventPK(eventID), EmailSK(email), &ref); err != nil {
		if errors.Is(err, ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	_, err := s.db.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:                 s.table,
		Key:                       key(EventPK(eventID), ParticipantSK(ref.ParticipantID)),
		UpdateExpression:          aws.String("SET #name = :to"),
		ConditionExpression:       aws.String("attribute_exists(PK) AND #name = :from"),
		ExpressionAttributeNames:  map[string]string{"#name": "name"},
		ExpressionAttributeValues: map[string]av{":to": str(to), ":from": str(from)},
	})
	if conditionFailed(err) {
		return false, nil
	}
	return err == nil, err
}

func (s *Store) MarkJoined(ctx context.Context, eventID, participantID string) error {
	_, err := s.db.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:                 s.table,
		Key:                       key(EventPK(eventID), ParticipantSK(participantID)),
		UpdateExpression:          aws.String("SET joined = :yes"),
		ConditionExpression:       aws.String("attribute_exists(PK)"),
		ExpressionAttributeValues: map[string]av{":yes": &types.AttributeValueMemberBOOL{Value: true}},
	})
	if conditionFailed(err) {
		return ErrNotFound
	}
	return err
}

// --- messages and wishlists ---

// noteAlertAttrs are the participant attributes for one thread's alerts
// (see models.Participant): the pending alert job, and the last email's time.
func noteAlertAttrs(from string) (alert, sentAt string) {
	if from == models.NotesFromSanta {
		return "noteAlertFromSanta", "noteAlertedFromSantaAt"
	}
	return "noteAlertFromSantee", "noteAlertedFromSanteeAt"
}

// ClaimNoteAlert makes jobID the alert for a participant's unread notes from
// `from`, unless one is already pending (they haven't opened the thread since
// it was queued), so a burst of notes sends one email. It returns whether
// jobID won, and when they were last emailed about the thread.
func (s *Store) ClaimNoteAlert(ctx context.Context, eventID, participantID, from, jobID string) (bool, string, error) {
	alert, sentAt := noteAlertAttrs(from)
	res, err := s.db.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:                 s.table,
		Key:                       key(EventPK(eventID), ParticipantSK(participantID)),
		UpdateExpression:          aws.String("SET #a = :job"),
		ConditionExpression:       aws.String("attribute_exists(PK) AND attribute_not_exists(#a)"),
		ExpressionAttributeNames:  map[string]string{"#a": alert},
		ExpressionAttributeValues: map[string]av{":job": str(jobID)},
		ReturnValues:              types.ReturnValueAllOld,
	})
	if conditionFailed(err) {
		return false, "", nil
	}
	if err != nil {
		return false, "", err
	}
	var last string
	if v, ok := res.Attributes[sentAt].(*types.AttributeValueMemberS); ok {
		last = v.Value
	}
	return true, last, nil
}

// ClearNoteAlert drops the pending alert when they open the thread, so the
// next note emails them again. An alert job still queued then finds it isn't
// the pending one any more and sends nothing.
func (s *Store) ClearNoteAlert(ctx context.Context, eventID, participantID, from string) error {
	alert, _ := noteAlertAttrs(from)
	_, err := s.db.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:                s.table,
		Key:                      key(EventPK(eventID), ParticipantSK(participantID)),
		UpdateExpression:         aws.String("REMOVE #a"),
		ConditionExpression:      aws.String("attribute_exists(PK)"),
		ExpressionAttributeNames: map[string]string{"#a": alert},
	})
	if conditionFailed(err) {
		return nil
	}
	return err
}

// MarkNoteAlertSent records that the alert job jobID is emailing them now,
// for the cooldown. It returns false, and records nothing, if jobID isn't the
// pending alert any more (they've opened the thread since), so the worker
// sends nothing.
func (s *Store) MarkNoteAlertSent(ctx context.Context, eventID, participantID, from, jobID string, at time.Time) (bool, error) {
	alert, sentAt := noteAlertAttrs(from)
	_, err := s.db.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:                 s.table,
		Key:                       key(EventPK(eventID), ParticipantSK(participantID)),
		UpdateExpression:          aws.String("SET #s = :at"),
		ConditionExpression:       aws.String("#a = :job"),
		ExpressionAttributeNames:  map[string]string{"#a": alert, "#s": sentAt},
		ExpressionAttributeValues: map[string]av{":job": str(jobID), ":at": str(at.UTC().Format(time.RFC3339))},
	})
	if conditionFailed(err) {
		return false, nil
	}
	return err == nil, err
}

func (s *Store) PutMessage(ctx context.Context, eventID string, m models.Message) error {
	it, err := item(EventPK(eventID), MessageSK(m.SantaID, m.SanteeID, m.SentAt, m.ID), m, nil)
	if err != nil {
		return err
	}
	_, err = s.db.PutItem(ctx, &dynamodb.PutItemInput{TableName: s.table, Item: it})
	return err
}

// ListThread returns the messages between a santa and santee, oldest first.
func (s *Store) ListThread(ctx context.Context, eventID, santaID, santeeID string) ([]models.Message, error) {
	ms := []models.Message{}
	err := s.queryPrefix(ctx, EventPK(eventID), ThreadPrefix(santaID, santeeID), &ms)
	return ms, err
}

func (s *Store) ListWishes(ctx context.Context, eventID, participantID string) ([]models.WishItem, error) {
	ws := []models.WishItem{}
	err := s.queryPrefix(ctx, EventPK(eventID), WishPrefix(participantID), &ws)
	return ws, err
}

// --- videos ---

// A video item holds two things: the MP4 that plays now (outputKey,
// durationSec) and the latest upload attempt (uploadId, status, error). A new
// upload only changes the attempt, so the old MP4 keeps playing until the new
// one is converted, and stays if the new one fails or is abandoned.

// ErrStaleVideo means the video item now belongs to a newer upload (or is gone),
// so a result for the older upload must not be saved.
var ErrStaleVideo = errors.New("video was replaced by a newer upload")

// StartVideoUpload records a new upload attempt for v's pair. The MP4 that
// plays now, if any, is left alone.
func (s *Store) StartVideoUpload(ctx context.Context, eventID string, v models.Video) error {
	_, err := s.db.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: s.table,
		Key:       key(EventPK(eventID), VideoSK(v.SantaID, v.SanteeID)),
		UpdateExpression: aws.String("SET santaId = :santa, santeeId = :santee, uploadId = :id, #status = :status, " +
			"contentType = :ct, sourceKey = :src, updatedAt = :at REMOVE #error"),
		ExpressionAttributeNames: map[string]string{"#status": "status", "#error": "error"},
		ExpressionAttributeValues: map[string]av{
			":santa": str(v.SantaID), ":santee": str(v.SanteeID), ":id": str(v.UploadID), ":status": str(v.Status),
			":ct": str(v.ContentType), ":src": str(v.SourceKey), ":at": str(v.UpdatedAt),
		},
	})
	return err
}

// CancelVideoUpload forgets the upload in progress for this pair, so the
// upload check and the transcoder both skip it (they match on the upload ID).
// With an earlier MP4 the video goes back to ready, still playing that one;
// without, the record is removed. Returns the cancelled upload's source key so
// any part of it already in S3 can be deleted. ErrStaleVideo if the file has
// already arrived (or there's no upload in progress); ErrNotFound with no video.
func (s *Store) CancelVideoUpload(ctx context.Context, eventID, santaID, santeeID string) (sourceKey string, err error) {
	v, err := s.GetVideo(ctx, eventID, santaID, santeeID)
	if err != nil {
		return "", err
	}
	if v.Status != models.VideoUploading {
		return "", ErrStaleVideo
	}
	k := key(EventPK(eventID), VideoSK(santaID, santeeID))
	cond := aws.String("uploadId = :id AND #status = :up")
	names := map[string]string{"#status": "status"}
	values := map[string]av{":id": str(v.UploadID), ":up": str(models.VideoUploading)}
	if v.OutputKey == "" {
		_, err = s.db.DeleteItem(ctx, &dynamodb.DeleteItemInput{
			TableName: s.table, Key: k, ConditionExpression: cond,
			ExpressionAttributeNames: names, ExpressionAttributeValues: values,
		})
	} else {
		values[":ready"] = str(models.VideoReady)
		values[":at"] = str(s.Now().UTC().Format(time.RFC3339))
		names["#error"] = "error"
		_, err = s.db.UpdateItem(ctx, &dynamodb.UpdateItemInput{
			TableName: s.table, Key: k, ConditionExpression: cond,
			UpdateExpression:         aws.String("SET #status = :ready, updatedAt = :at REMOVE uploadId, sourceKey, #error"),
			ExpressionAttributeNames: names, ExpressionAttributeValues: values,
		})
	}
	if conditionFailed(err) {
		return "", ErrStaleVideo // it arrived (or was replaced) just now
	}
	return v.SourceKey, err
}

// DeleteVideo removes a pair's video record, whatever it's doing, and returns
// it so its files can be deleted. An upload check or transcoder still working
// on it finds no record and drops its work (they match on the upload ID).
// ErrNotFound with no video.
func (s *Store) DeleteVideo(ctx context.Context, eventID, santaID, santeeID string) (models.Video, error) {
	var v models.Video
	res, err := s.db.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName:           s.table,
		Key:                 key(EventPK(eventID), VideoSK(santaID, santeeID)),
		ConditionExpression: aws.String("attribute_exists(PK)"),
		ReturnValues:        types.ReturnValueAllOld,
	})
	if conditionFailed(err) {
		return v, ErrNotFound
	}
	if err != nil {
		return v, err
	}
	err = attributevalue.UnmarshalMap(res.Attributes, &v)
	return v, err
}

func (s *Store) GetVideo(ctx context.Context, eventID, santaID, santeeID string) (models.Video, error) {
	var v models.Video
	err := s.get(ctx, EventPK(eventID), VideoSK(santaID, santeeID), &v)
	return v, err
}

// ListVideos returns every video item in the event.
func (s *Store) ListVideos(ctx context.Context, eventID string) ([]models.Video, error) {
	vs := []models.Video{}
	err := s.queryPrefix(ctx, EventPK(eventID), PrefixVideo, &vs)
	return vs, err
}

// VideoUpdate is the transcoder's progress on one upload. Empty fields are left as they are.
type VideoUpdate struct {
	Status string
	// OutputKey, when set, makes this upload's MP4 the one that plays. The MP4
	// it replaces moves to previousKey for the transcoder to delete.
	OutputKey   string
	DurationSec float64
	Error       string
	// ClearPrevious removes previousKey once that MP4 has been deleted.
	ClearPrevious bool
	// OnlyIfStatus, when set, saves only if the status is still this one.
	// Otherwise the update is stale (ErrStaleVideo).
	OnlyIfStatus string
}

// UpdateVideo saves progress for uploadID. It returns ErrStaleVideo if the
// pair's video has a newer upload since.
func (s *Store) UpdateVideo(ctx context.Context, eventID, santaID, santeeID, uploadID string, u VideoUpdate) error {
	if u.OutputKey != "" && u.ClearPrevious {
		return errors.New("UpdateVideo: set OutputKey and ClearPrevious in separate updates")
	}
	set := []string{"#status = :status", "updatedAt = :at"}
	var remove []string
	names := map[string]string{"#status": "status"}
	values := map[string]av{
		":id": str(uploadID), ":status": str(u.Status), ":at": str(s.Now().UTC().Format(time.RFC3339)),
	}
	if u.OutputKey != "" {
		// Update expressions read the item as it was, so previousKey gets the old outputKey.
		set = append(set, "previousKey = if_not_exists(outputKey, :none)", "outputKey = :out", "durationSec = :dur")
		values[":out"], values[":none"] = str(u.OutputKey), str("")
		values[":dur"] = &types.AttributeValueMemberN{Value: strconv.FormatFloat(u.DurationSec, 'f', 1, 64)}
	}
	if u.Error != "" {
		set = append(set, "#error = :err")
		values[":err"] = str(u.Error)
	} else {
		remove = append(remove, "#error")
	}
	names["#error"] = "error"
	if u.ClearPrevious {
		remove = append(remove, "previousKey")
	}
	cond := "uploadId = :id"
	if u.OnlyIfStatus != "" {
		cond += " AND #status = :was"
		values[":was"] = str(u.OnlyIfStatus)
	}
	expr := "SET " + strings.Join(set, ", ")
	if len(remove) > 0 {
		expr += " REMOVE " + strings.Join(remove, ", ")
	}
	_, err := s.db.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:                 s.table,
		Key:                       key(EventPK(eventID), VideoSK(santaID, santeeID)),
		UpdateExpression:          aws.String(expr),
		ConditionExpression:       aws.String(cond),
		ExpressionAttributeNames:  names,
		ExpressionAttributeValues: values,
	})
	if conditionFailed(err) {
		return ErrStaleVideo
	}
	return err
}

// --- party reveal and unlock ---

// AdvanceReveal shows one more pair: from is how many were shown when the
// event was read. On the first step, order is saved; later steps pass nil.
// ErrConflict means another reveal got there first (or the event isn't drawn).
func (s *Store) AdvanceReveal(ctx context.Context, eventID string, order []string, from int) error {
	in := &dynamodb.UpdateItemInput{
		TableName:                s.table,
		Key:                      key(EventPK(eventID), SKMeta),
		ExpressionAttributeNames: map[string]string{"#status": "status"},
		ExpressionAttributeValues: map[string]av{
			":next": num(int64(from + 1)), ":assigned": str(models.StatusAssigned),
		},
	}
	if order != nil {
		if len(order) == 0 {
			return errors.New("AdvanceReveal: empty order")
		}
		l, err := attributevalue.Marshal(order)
		if err != nil {
			return err
		}
		in.UpdateExpression = aws.String("SET revealOrder = :order, revealed = :next")
		in.ConditionExpression = aws.String("attribute_not_exists(revealOrder) AND #status = :assigned")
		in.ExpressionAttributeValues[":order"] = l
	} else {
		in.UpdateExpression = aws.String("SET revealed = :next")
		in.ConditionExpression = aws.String("revealed = :from AND size(revealOrder) > :from AND #status = :assigned")
		in.ExpressionAttributeValues[":from"] = num(int64(from))
	}
	_, err := s.db.UpdateItem(ctx, in)
	if conditionFailed(err) {
		return ErrConflict
	}
	return err
}

// UnlockVideos sets videosUnlockedAt. It returns false, with no error, if the
// videos were already unlocked, so the unlock emails go out only once.
func (s *Store) UnlockVideos(ctx context.Context, eventID, at string) (bool, error) {
	_, err := s.db.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:                 s.table,
		Key:                       key(EventPK(eventID), SKMeta),
		UpdateExpression:          aws.String("SET videosUnlockedAt = :at"),
		ConditionExpression:       aws.String("attribute_not_exists(videosUnlockedAt) AND #status = :assigned"),
		ExpressionAttributeNames:  map[string]string{"#status": "status"},
		ExpressionAttributeValues: map[string]av{":at": str(at), ":assigned": str(models.StatusAssigned)},
	})
	if !conditionFailed(err) {
		return err == nil, err
	}
	ev, err := s.GetEvent(ctx, eventID)
	if err != nil {
		return false, err
	}
	if ev.VideosUnlockedAt != "" {
		return false, nil
	}
	return false, ErrEventLocked
}

// ClearDrawEmailsPending records that the draw emails are on the queue.
func (s *Store) ClearDrawEmailsPending(ctx context.Context, eventID string) error {
	return s.clearPending(ctx, eventID, "drawEmailsPending", &types.AttributeValueMemberBOOL{Value: true})
}

// ClearDetailEmailsPending records that the emails for the edit `id` are on
// the queue. A newer edit's ID is left alone: its emails are still to come.
func (s *Store) ClearDetailEmailsPending(ctx context.Context, eventID, id string) error {
	return s.clearPending(ctx, eventID, "detailEmailsPending", str(id))
}

// clearPending removes an event attribute if it still has this value.
func (s *Store) clearPending(ctx context.Context, eventID, attr string, value av) error {
	_, err := s.db.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:                 s.table,
		Key:                       key(EventPK(eventID), SKMeta),
		UpdateExpression:          aws.String("REMOVE #a"),
		ConditionExpression:       aws.String("#a = :v"),
		ExpressionAttributeNames:  map[string]string{"#a": attr},
		ExpressionAttributeValues: map[string]av{":v": value},
	})
	if conditionFailed(err) {
		return nil
	}
	return err
}

// MarkUnlockEmailsQueued records that the unlock emails are on the queue.
func (s *Store) MarkUnlockEmailsQueued(ctx context.Context, eventID string) error {
	_, err := s.db.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:                 s.table,
		Key:                       key(EventPK(eventID), SKMeta),
		UpdateExpression:          aws.String("SET unlockEmailsQueued = :yes"),
		ConditionExpression:       aws.String("attribute_exists(PK)"),
		ExpressionAttributeValues: map[string]av{":yes": &types.AttributeValueMemberBOOL{Value: true}},
	})
	if conditionFailed(err) {
		return ErrNotFound
	}
	return err
}

// --- host email sign-in ---

type loginToken struct {
	Email string `dynamodbav:"email"`
	TTL   int64  `dynamodbav:"ttl"`
}

func (s *Store) PutLogin(ctx context.Context, rawToken, email string, expires time.Time) error {
	it, err := item(LoginPK(rawToken), SKLogin, loginToken{email, expires.Unix()}, nil)
	if err != nil {
		return err
	}
	_, err = s.db.PutItem(ctx, &dynamodb.PutItemInput{TableName: s.table, Item: it})
	return err
}

// ConsumeLogin deletes a sign-in token and returns its email. Each link works once.
func (s *Store) ConsumeLogin(ctx context.Context, rawToken string) (string, error) {
	res, err := s.db.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName:           s.table,
		Key:                 key(LoginPK(rawToken), SKLogin),
		ConditionExpression: aws.String("attribute_exists(PK)"),
		ReturnValues:        types.ReturnValueAllOld,
	})
	if conditionFailed(err) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	var tok loginToken
	if err := attributevalue.UnmarshalMap(res.Attributes, &tok); err != nil {
		return "", err
	}
	if s.expired(tok.TTL) {
		return "", ErrNotFound
	}
	return tok.Email, nil
}

type session struct {
	models.Host
	TTL int64 `dynamodbav:"ttl"`
}

func (s *Store) PutSession(ctx context.Context, rawToken string, h models.Host, expires time.Time) error {
	it, err := item(SessionPK(rawToken), SKSession, session{h, expires.Unix()}, nil)
	if err != nil {
		return err
	}
	_, err = s.db.PutItem(ctx, &dynamodb.PutItemInput{TableName: s.table, Item: it})
	return err
}

func (s *Store) GetSession(ctx context.Context, rawToken string) (models.Host, error) {
	var sess session
	if err := s.get(ctx, SessionPK(rawToken), SKSession, &sess); err != nil {
		return models.Host{}, err
	}
	if s.expired(sess.TTL) {
		return models.Host{}, ErrNotFound
	}
	return sess.Host, nil
}

func (s *Store) DeleteSession(ctx context.Context, rawToken string) error {
	_, err := s.db.DeleteItem(ctx, &dynamodb.DeleteItemInput{TableName: s.table, Key: key(SessionPK(rawToken), SKSession)})
	return err
}

// AllowOnce is true at most once per window for a key. Used to rate-limit sign-in emails.
func (s *Store) AllowOnce(ctx context.Context, rateKey string, window time.Duration) (bool, error) {
	now := s.Now()
	_, err := s.db.PutItem(ctx, &dynamodb.PutItemInput{
		TableName:                 s.table,
		Item:                      map[string]av{AttrPK: str(RatePK(rateKey)), AttrSK: str(SKRate), AttrTTL: num(now.Add(window).Unix())},
		ConditionExpression:       aws.String("attribute_not_exists(PK) OR #ttl <= :now"),
		ExpressionAttributeNames:  map[string]string{"#ttl": AttrTTL},
		ExpressionAttributeValues: map[string]av{":now": num(now.Unix())},
	})
	if conditionFailed(err) {
		return false, nil
	}
	return err == nil, err
}

// ClearRate undoes AllowOnce, for when the action it allowed failed.
func (s *Store) ClearRate(ctx context.Context, rateKey string) error {
	_, err := s.db.DeleteItem(ctx, &dynamodb.DeleteItemInput{TableName: s.table, Key: key(RatePK(rateKey), SKRate)})
	return err
}

// --- worker job de-duplication ---

func (s *Store) JobDone(ctx context.Context, jobID string) (bool, error) {
	var v struct{}
	err := s.get(ctx, JobPK(jobID), SKSent, &v)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

func (s *Store) MarkJobDone(ctx context.Context, jobID string, keep time.Duration) error {
	_, err := s.db.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: s.table,
		Item:      map[string]av{AttrPK: str(JobPK(jobID)), AttrSK: str(SKSent), AttrTTL: num(s.Now().Add(keep).Unix())},
	})
	return err
}
