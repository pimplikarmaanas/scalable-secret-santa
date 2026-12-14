package clients

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
)

type DynamoDBAPI interface {
	GetItem(context.Context, *dynamodb.GetItemInput, ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error)
	PutItem(context.Context, *dynamodb.PutItemInput, ...func(*dynamodb.Options)) (*dynamodb.PutItemOutput, error)
	UpdateItem(context.Context, *dynamodb.UpdateItemInput, ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error)
	DeleteItem(context.Context, *dynamodb.DeleteItemInput, ...func(*dynamodb.Options)) (*dynamodb.DeleteItemOutput, error)
	Query(context.Context, *dynamodb.QueryInput, ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error)
	TransactWriteItems(context.Context, *dynamodb.TransactWriteItemsInput, ...func(*dynamodb.Options)) (*dynamodb.TransactWriteItemsOutput, error)
	BatchWriteItem(context.Context, *dynamodb.BatchWriteItemInput, ...func(*dynamodb.Options)) (*dynamodb.BatchWriteItemOutput, error)
}

type DynamoDB struct {
	db    DynamoDBAPI
	table *string
	Now   func() time.Time
}

func NewDynamoDB(db DynamoDBAPI, table string) *DynamoDB {
	return &DynamoDB{db: db, table: aws.String(table), Now: time.Now}
}

type av = types.AttributeValue

func str(s string) *types.AttributeValueMemberS { return &types.AttributeValueMemberS{Value: s} }

func num(n int64) *types.AttributeValueMemberN {
	return &types.AttributeValueMemberN{Value: strconv.FormatInt(n, 10)}
}

func key(pk, sk string) map[string]av { return map[string]av{AttrPK: str(pk), AttrSK: str(sk)} }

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

func (s *DynamoDB) get(ctx context.Context, pk, sk string, out any) error {
	res, err := s.db.GetItem(ctx, &dynamodb.GetItemInput{TableName: s.table, Key: key(pk, sk), ConsistentRead: aws.Bool(true)})
	if err != nil {
		return err
	}
	if res.Item == nil {
		return models.ErrNotFound
	}
	return attributevalue.UnmarshalMap(res.Item, out)
}

func (s *DynamoDB) queryPrefix(ctx context.Context, pk, prefix string, out any) error {
	in := &dynamodb.QueryInput{
		TableName:                 s.table,
		KeyConditionExpression:    aws.String("PK = :pk AND begins_with(SK, :prefix)"),
		ExpressionAttributeValues: map[string]av{":pk": str(pk), ":prefix": str(prefix)},
		ConsistentRead:            aws.Bool(true),
	}
	return s.queryAll(ctx, in, out)
}

func (s *DynamoDB) queryAll(ctx context.Context, in *dynamodb.QueryInput, out any) error {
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

// DynamoDB deletes expired items late, so reads check the ttl too.
func (s *DynamoDB) expired(ttl int64) bool { return ttl <= s.Now().Unix() }

func (s *DynamoDB) PutHost(ctx context.Context, h models.Host) error {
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

func (s *DynamoDB) SetHostName(ctx context.Context, hostID, name string) (models.Host, error) {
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
		return h, models.ErrNotFound
	}
	if err != nil {
		return h, err
	}
	err = attributevalue.UnmarshalMap(res.Attributes, &h)
	return h, err
}

func (s *DynamoDB) GetHost(ctx context.Context, hostID string) (models.Host, error) {
	var h models.Host
	err := s.get(ctx, HostPK(hostID), SKProfile, &h)
	return h, err
}

func (s *DynamoDB) CreateEvent(ctx context.Context, ev models.Event) error {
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

func (s *DynamoDB) GetEvent(ctx context.Context, eventID string) (models.Event, error) {
	var ev models.Event
	err := s.get(ctx, EventPK(eventID), SKMeta, &ev)
	return ev, err
}

func (s *DynamoDB) UpdateEventDetails(ctx context.Context, ev models.Event, attrs []string) (models.Event, error) {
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
		return models.Event{}, models.ErrNotFound
	}
	if err != nil {
		return models.Event{}, err
	}
	var out models.Event
	err = attributevalue.UnmarshalMap(res.Attributes, &out)
	return out, err
}

func (s *DynamoDB) ListEvents(ctx context.Context, hostID string) ([]models.Event, error) {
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

func (s *DynamoDB) DeleteEvent(ctx context.Context, eventID string) error {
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
		return models.ErrNotFound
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

func (s *DynamoDB) deleteKeys(ctx context.Context, keys []map[string]av) error {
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

func (s *DynamoDB) GetParticipant(ctx context.Context, eventID, participantID string) (models.Participant, error) {
	var p models.Participant
	err := s.get(ctx, EventPK(eventID), ParticipantSK(participantID), &p)
	return p, err
}

func (s *DynamoDB) ListParticipants(ctx context.Context, eventID string) ([]models.Participant, error) {
	ps := []models.Participant{}
	err := s.queryPrefix(ctx, EventPK(eventID), PrefixParticipant, &ps)
	return ps, err
}

func (s *DynamoDB) participantWrites(p models.Participant) ([]types.TransactWriteItem, error) {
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

func (s *DynamoDB) participantDeletes(p models.Participant) []types.TransactWriteItem {
	writes := []types.TransactWriteItem{
		{Delete: &types.Delete{TableName: s.table, Key: key(EventPK(p.EventID), ParticipantSK(p.ID)), ConditionExpression: aws.String("attribute_exists(PK)")}},
		{Delete: &types.Delete{TableName: s.table, Key: key(EventPK(p.EventID), EmailSK(p.Email))}},
	}
	if p.TokenHash != "" {
		writes = append(writes, types.TransactWriteItem{Delete: &types.Delete{TableName: s.table, Key: key(TokenPKForHash(p.TokenHash), SKToken)}})
	}
	return writes
}

func (s *DynamoDB) AddParticipant(ctx context.Context, p models.Participant) error {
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
		return models.ErrDuplicateEmail
	case failed[2]:
		ev, getErr := s.GetEvent(ctx, p.EventID)
		if getErr != nil {
			return getErr
		}
		if ev.Status != models.StatusDraft {
			return models.ErrEventLocked
		}
		return models.ErrEventFull
	default:
		return models.ErrConflict
	}
}

func (s *DynamoDB) RemoveParticipant(ctx context.Context, p models.Participant) error {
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
		return models.ErrNotFound
	case failed[len(failed)-1]:
		return models.ErrEventLocked
	default:
		return models.ErrConflict
	}
}

func (s *DynamoDB) CommitDraw(ctx context.Context, c models.DrawCommit) error {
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
		return models.ErrConflict
	}
	return err
}

type inviteToken struct {
	EventID       string `dynamodbav:"eventId"`
	ParticipantID string `dynamodbav:"participantId"`
	TTL           int64  `dynamodbav:"ttl"`
	FromEmail     bool   `dynamodbav:"fromEmail,omitempty"`
	InviteHash    string `dynamodbav:"inviteHash,omitempty"`
}

func (s *DynamoDB) AddEmailLink(ctx context.Context, p models.Participant, rawToken string, expires time.Time) error {
	tok, err := item(TokenPK(rawToken), SKToken, inviteToken{p.EventID, p.ID, expires.Unix(), true, p.TokenHash}, nil)
	if err != nil {
		return err
	}
	_, err = s.db.PutItem(ctx, &dynamodb.PutItemInput{TableName: s.table, Item: tok})
	return err
}

func (s *DynamoDB) RotateInvite(ctx context.Context, p models.Participant, rawToken string, expires time.Time) error {
	tok, err := item(TokenPK(rawToken), SKToken, inviteToken{EventID: p.EventID, ParticipantID: p.ID, TTL: expires.Unix()}, nil)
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
		if _, getErr := s.GetParticipant(ctx, p.EventID, p.ID); errors.Is(getErr, models.ErrNotFound) {
			return models.ErrNotFound
		}
		return models.ErrConflict
	}
	return err
}

func (s *DynamoDB) LookupInvite(ctx context.Context, rawToken string) (eventID, participantID, inviteHash string, err error) {
	var tok inviteToken
	if err := s.get(ctx, TokenPK(rawToken), SKToken, &tok); err != nil {
		return "", "", "", err
	}
	if s.expired(tok.TTL) {
		return "", "", "", models.ErrNotFound
	}
	if !tok.FromEmail {
		tok.InviteHash = HashToken(rawToken)
	}
	return tok.EventID, tok.ParticipantID, tok.InviteHash, nil
}

func (s *DynamoDB) RenameParticipantByEmail(ctx context.Context, eventID, email, from, to string) (bool, error) {
	var ref struct {
		ParticipantID string `dynamodbav:"participantId"`
	}
	if err := s.get(ctx, EventPK(eventID), EmailSK(email), &ref); err != nil {
		if errors.Is(err, models.ErrNotFound) {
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

func (s *DynamoDB) MarkJoined(ctx context.Context, eventID, participantID string) error {
	_, err := s.db.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:                 s.table,
		Key:                       key(EventPK(eventID), ParticipantSK(participantID)),
		UpdateExpression:          aws.String("SET joined = :yes"),
		ConditionExpression:       aws.String("attribute_exists(PK)"),
		ExpressionAttributeValues: map[string]av{":yes": &types.AttributeValueMemberBOOL{Value: true}},
	})
	if conditionFailed(err) {
		return models.ErrNotFound
	}
	return err
}

func noteAlertAttrs(from string) (alert, sentAt string) {
	if from == models.NotesFromSanta {
		return "noteAlertFromSanta", "noteAlertedFromSantaAt"
	}
	return "noteAlertFromSantee", "noteAlertedFromSanteeAt"
}

func (s *DynamoDB) ClaimNoteAlert(ctx context.Context, eventID, participantID, from, jobID string) (bool, string, error) {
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

func (s *DynamoDB) ClearNoteAlert(ctx context.Context, eventID, participantID, from string) error {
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

func (s *DynamoDB) MarkNoteAlertSent(ctx context.Context, eventID, participantID, from, jobID string, at time.Time) (bool, error) {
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

func (s *DynamoDB) PutMessage(ctx context.Context, eventID string, m models.Message) error {
	it, err := item(EventPK(eventID), MessageSK(m.SantaID, m.SanteeID, m.SentAt, m.ID), m, nil)
	if err != nil {
		return err
	}
	_, err = s.db.PutItem(ctx, &dynamodb.PutItemInput{TableName: s.table, Item: it})
	return err
}

func (s *DynamoDB) ListThread(ctx context.Context, eventID, santaID, santeeID string) ([]models.Message, error) {
	ms := []models.Message{}
	err := s.queryPrefix(ctx, EventPK(eventID), ThreadPrefix(santaID, santeeID), &ms)
	return ms, err
}

func (s *DynamoDB) ListWishes(ctx context.Context, eventID, participantID string) ([]models.WishItem, error) {
	ws := []models.WishItem{}
	if err := s.queryPrefix(ctx, EventPK(eventID), WishPrefix(participantID), &ws); err != nil {
		return nil, err
	}
	slices.SortFunc(ws, func(a, b models.WishItem) int {
		return cmp.Or(cmp.Compare(a.Rank, b.Rank), cmp.Compare(a.ID, b.ID))
	})
	return ws, nil
}

func (s *DynamoDB) AddWish(ctx context.Context, eventID, participantID string, w models.WishItem) (models.WishItem, error) {
	ws, err := s.ListWishes(ctx, eventID, participantID)
	if err != nil {
		return w, err
	}
	if len(ws) >= models.MaxWishes {
		return w, models.ErrWishlistFull
	}
	w.Rank = 0
	if len(ws) > 0 {
		w.Rank = ws[len(ws)-1].Rank + 1
	}
	it, err := item(EventPK(eventID), WishSK(participantID, w.ID), w, nil)
	if err != nil {
		return w, err
	}
	_, err = s.db.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: s.table, Item: it, ConditionExpression: aws.String("attribute_not_exists(PK)"),
	})
	return w, err
}

func (s *DynamoDB) UpdateWish(ctx context.Context, eventID, participantID string, w models.WishItem) (models.WishItem, error) {
	var set, remove []string
	names := map[string]string{}
	values := map[string]av{}
	for _, f := range []struct{ attr, value string }{{"title", w.Title}, {"url", w.URL}, {"price", w.Price}, {"note", w.Note}} {
		names["#"+f.attr] = f.attr
		if f.value == "" {
			remove = append(remove, "#"+f.attr)
		} else {
			set = append(set, "#"+f.attr+" = :"+f.attr)
			values[":"+f.attr] = str(f.value)
		}
	}
	expr := "SET " + strings.Join(set, ", ")
	if len(remove) > 0 {
		expr += " REMOVE " + strings.Join(remove, ", ")
	}
	res, err := s.db.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:                 s.table,
		Key:                       key(EventPK(eventID), WishSK(participantID, w.ID)),
		UpdateExpression:          aws.String(expr),
		ConditionExpression:       aws.String("attribute_exists(PK)"),
		ExpressionAttributeNames:  names,
		ExpressionAttributeValues: values,
		ReturnValues:              types.ReturnValueAllNew,
	})
	if conditionFailed(err) {
		return w, models.ErrNotFound
	}
	if err != nil {
		return w, err
	}
	var out models.WishItem
	err = attributevalue.UnmarshalMap(res.Attributes, &out)
	return out, err
}

func (s *DynamoDB) DeleteWish(ctx context.Context, eventID, participantID, itemID string) error {
	_, err := s.db.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName:           s.table,
		Key:                 key(EventPK(eventID), WishSK(participantID, itemID)),
		ConditionExpression: aws.String("attribute_exists(PK)"),
	})
	if conditionFailed(err) {
		return models.ErrNotFound
	}
	return err
}

func (s *DynamoDB) ReorderWishes(ctx context.Context, eventID, participantID string, itemIDs []string) error {
	if len(itemIDs) == 0 {
		return nil
	}
	writes := make([]types.TransactWriteItem, len(itemIDs))
	for i, id := range itemIDs {
		writes[i] = types.TransactWriteItem{Update: &types.Update{
			TableName:                 s.table,
			Key:                       key(EventPK(eventID), WishSK(participantID, id)),
			UpdateExpression:          aws.String("SET #rank = :rank"),
			ConditionExpression:       aws.String("attribute_exists(PK)"),
			ExpressionAttributeNames:  map[string]string{"#rank": "rank"},
			ExpressionAttributeValues: map[string]av{":rank": num(int64(i))},
		}}
	}
	_, err := s.db.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{TransactItems: writes})
	if cancelReasons(err) != nil {
		return models.ErrConflict
	}
	return err
}

func (s *DynamoDB) DeleteWishes(ctx context.Context, eventID, participantID string) error {
	ws, err := s.ListWishes(ctx, eventID, participantID)
	if err != nil {
		return err
	}
	keys := make([]map[string]av, len(ws))
	for i, w := range ws {
		keys[i] = key(EventPK(eventID), WishSK(participantID, w.ID))
	}
	return s.deleteKeys(ctx, keys)
}

func (s *DynamoDB) StartVideoUpload(ctx context.Context, eventID string, v models.Video) error {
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

func (s *DynamoDB) CancelVideoUpload(ctx context.Context, eventID, santaID, santeeID string) (sourceKey string, err error) {
	v, err := s.GetVideo(ctx, eventID, santaID, santeeID)
	if err != nil {
		return "", err
	}
	if v.Status != models.VideoUploading {
		return "", models.ErrStaleVideo
	}
	k := key(EventPK(eventID), VideoSK(santaID, santeeID))
	cond := aws.String("uploadId = :id AND #status = :up")
	names := map[string]string{"#status": "status"}
	values := map[string]av{":id": str(v.UploadID), ":up": str(models.VideoUploading)}
	if !v.Playable() {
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
		return "", models.ErrStaleVideo
	}
	return v.SourceKey, err
}

func (s *DynamoDB) SetVideoLink(ctx context.Context, eventID string, v models.Video) (models.Video, error) {
	var old models.Video
	it, err := item(EventPK(eventID), VideoSK(v.SantaID, v.SanteeID), v, nil)
	if err != nil {
		return old, err
	}
	res, err := s.db.PutItem(ctx, &dynamodb.PutItemInput{TableName: s.table, Item: it, ReturnValues: types.ReturnValueAllOld})
	if err != nil {
		return old, err
	}
	err = attributevalue.UnmarshalMap(res.Attributes, &old)
	return old, err
}

func (s *DynamoDB) DeleteVideo(ctx context.Context, eventID, santaID, santeeID string) (models.Video, error) {
	var v models.Video
	res, err := s.db.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName:           s.table,
		Key:                 key(EventPK(eventID), VideoSK(santaID, santeeID)),
		ConditionExpression: aws.String("attribute_exists(PK)"),
		ReturnValues:        types.ReturnValueAllOld,
	})
	if conditionFailed(err) {
		return v, models.ErrNotFound
	}
	if err != nil {
		return v, err
	}
	err = attributevalue.UnmarshalMap(res.Attributes, &v)
	return v, err
}

func (s *DynamoDB) GetVideo(ctx context.Context, eventID, santaID, santeeID string) (models.Video, error) {
	var v models.Video
	err := s.get(ctx, EventPK(eventID), VideoSK(santaID, santeeID), &v)
	return v, err
}

func (s *DynamoDB) ListVideos(ctx context.Context, eventID string) ([]models.Video, error) {
	vs := []models.Video{}
	err := s.queryPrefix(ctx, EventPK(eventID), PrefixVideo, &vs)
	return vs, err
}

func (s *DynamoDB) UpdateVideo(ctx context.Context, eventID, santaID, santeeID, uploadID string, u models.VideoUpdate) error {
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
		// Update expressions read the old item, so previousKey gets the old outputKey.
		set = append(set, "previousKey = if_not_exists(outputKey, :none)", "outputKey = :out", "durationSec = :dur")
		values[":out"], values[":none"] = str(u.OutputKey), str("")
		values[":dur"] = &types.AttributeValueMemberN{Value: strconv.FormatFloat(u.DurationSec, 'f', 1, 64)}
		remove = append(remove, "youtubeId")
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
		return models.ErrStaleVideo
	}
	return err
}

func (s *DynamoDB) AdvanceReveal(ctx context.Context, eventID string, order []string, from int) error {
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
		return models.ErrConflict
	}
	return err
}

func (s *DynamoDB) UnlockVideos(ctx context.Context, eventID, at string) (bool, error) {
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
	return false, models.ErrEventLocked
}

func (s *DynamoDB) ClearDrawEmailsPending(ctx context.Context, eventID string) error {
	return s.clearPending(ctx, eventID, "drawEmailsPending", &types.AttributeValueMemberBOOL{Value: true})
}

func (s *DynamoDB) ClearDetailEmailsPending(ctx context.Context, eventID, id string) error {
	return s.clearPending(ctx, eventID, "detailEmailsPending", str(id))
}

func (s *DynamoDB) clearPending(ctx context.Context, eventID, attr string, value av) error {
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

func (s *DynamoDB) MarkUnlockEmailsQueued(ctx context.Context, eventID string) error {
	_, err := s.db.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:                 s.table,
		Key:                       key(EventPK(eventID), SKMeta),
		UpdateExpression:          aws.String("SET unlockEmailsQueued = :yes"),
		ConditionExpression:       aws.String("attribute_exists(PK)"),
		ExpressionAttributeValues: map[string]av{":yes": &types.AttributeValueMemberBOOL{Value: true}},
	})
	if conditionFailed(err) {
		return models.ErrNotFound
	}
	return err
}

type loginToken struct {
	Email string `dynamodbav:"email"`
	TTL   int64  `dynamodbav:"ttl"`
}

func (s *DynamoDB) PutLogin(ctx context.Context, rawToken, email string, expires time.Time) error {
	it, err := item(LoginPK(rawToken), SKLogin, loginToken{email, expires.Unix()}, nil)
	if err != nil {
		return err
	}
	_, err = s.db.PutItem(ctx, &dynamodb.PutItemInput{TableName: s.table, Item: it})
	return err
}

func (s *DynamoDB) ConsumeLogin(ctx context.Context, rawToken string) (string, error) {
	res, err := s.db.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName:           s.table,
		Key:                 key(LoginPK(rawToken), SKLogin),
		ConditionExpression: aws.String("attribute_exists(PK)"),
		ReturnValues:        types.ReturnValueAllOld,
	})
	if conditionFailed(err) {
		return "", models.ErrNotFound
	}
	if err != nil {
		return "", err
	}
	var tok loginToken
	if err := attributevalue.UnmarshalMap(res.Attributes, &tok); err != nil {
		return "", err
	}
	if s.expired(tok.TTL) {
		return "", models.ErrNotFound
	}
	return tok.Email, nil
}

type session struct {
	models.Host
	TTL int64 `dynamodbav:"ttl"`
}

func (s *DynamoDB) PutSession(ctx context.Context, rawToken string, h models.Host, expires time.Time) error {
	it, err := item(SessionPK(rawToken), SKSession, session{h, expires.Unix()}, nil)
	if err != nil {
		return err
	}
	_, err = s.db.PutItem(ctx, &dynamodb.PutItemInput{TableName: s.table, Item: it})
	return err
}

func (s *DynamoDB) GetSession(ctx context.Context, rawToken string) (models.Host, error) {
	var sess session
	if err := s.get(ctx, SessionPK(rawToken), SKSession, &sess); err != nil {
		return models.Host{}, err
	}
	if s.expired(sess.TTL) {
		return models.Host{}, models.ErrNotFound
	}
	return sess.Host, nil
}

func (s *DynamoDB) DeleteSession(ctx context.Context, rawToken string) error {
	_, err := s.db.DeleteItem(ctx, &dynamodb.DeleteItemInput{TableName: s.table, Key: key(SessionPK(rawToken), SKSession)})
	return err
}

func (s *DynamoDB) AllowOnce(ctx context.Context, rateKey string, window time.Duration) (bool, error) {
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

func (s *DynamoDB) ClearRate(ctx context.Context, rateKey string) error {
	_, err := s.db.DeleteItem(ctx, &dynamodb.DeleteItemInput{TableName: s.table, Key: key(RatePK(rateKey), SKRate)})
	return err
}

func (s *DynamoDB) JobDone(ctx context.Context, jobID string) (bool, error) {
	var v struct{}
	err := s.get(ctx, JobPK(jobID), SKSent, &v)
	if errors.Is(err, models.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

func (s *DynamoDB) MarkJobDone(ctx context.Context, jobID string, keep time.Duration) error {
	_, err := s.db.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: s.table,
		Item:      map[string]av{AttrPK: str(JobPK(jobID)), AttrSK: str(SKSent), AttrTTL: num(s.Now().Add(keep).Unix())},
	})
	return err
}
