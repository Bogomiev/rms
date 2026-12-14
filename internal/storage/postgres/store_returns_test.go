package postgres

import (
	"context"
	"testing"
)

// «АРМ товароведа» sees the return requests of the stores with their lines, marking codes and the sending to 1C: the
// active ones and those of the last days.
func TestStoreReturns(t *testing.T) {
	s := authTestStorage(t)
	ctx := context.Background()
	const store, caviar, trout = "00000000-0000-0000-0000-000000000001", "00000000-0000-0000-0000-0000000000a1", "00000000-0000-0000-0000-0000000000a2"
	const active, old, seller = "00000000-0000-0000-0000-0000000000c1", "00000000-0000-0000-0000-0000000000c2", "00000000-0000-0000-0000-0000000000d1"
	var manager int64
	if err := s.db.QueryRowContext(ctx, "INSERT INTO users(name,user_token,password) VALUES('Соколов','seller','x') RETURNING id").Scan(&manager); err != nil {
		t.Fatal(err)
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO stores(id,code,name,address) VALUES($1,'001','Первая','')`, []any{store}},
		{`INSERT INTO products(id,code,name,parent_id,marking_type) VALUES($1,'ЦБ-1','Икра','00000000-0000-0000-0000-000000000000','Икра'),($2,'ЦБ-2','Форель','00000000-0000-0000-0000-000000000000','')`, []any{caviar, trout}},
		{`INSERT INTO seller_events(store_id,seller_id,seller_name,kind,at) VALUES($1,$2,'Иванова','in',now())`, []any{store, seller}},
		{`INSERT INTO return_request(id,date,number,manager,store_id,seller,status) VALUES($1,now(),NULL,$3,$4,$5,'NEW'),($2,now()-interval '40 days','00042',$3,$4,$5,'COMPLETED')`, []any{active, old, manager, store, seller}},
		{`INSERT INTO return_request_items(return_request_id,line,product_id,amount,mark) VALUES($1,1,$2,1,'(01)1(21)a'),($1,1,$2,1,'(01)1(21)b'),($1,2,$3,1.5,NULL)`, []any{active, caviar, trout}},
		{`INSERT INTO message_queue(task_handler,payload,status,attempts,error_message) VALUES('return_request',jsonb_build_object('id',$1::text,'store_id',$2::text),0,3,'1С недоступна')`, []any{active, store}},
	} {
		if _, err := s.db.ExecContext(ctx, q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	list, err := s.StoreReturns(ctx, 30, "UTC")
	if err != nil || len(list) != 1 {
		t.Fatalf("list: %+v %v", list, err)
	}
	v := list[0]
	if v.ID != active || v.Status != "NEW" || v.Number != "" || v.StoreCode != "001" || v.Manager != "Соколов" || v.Seller != "Иванова" ||
		v.Lines != 2 || v.Units != 3.5 || v.Marks != 2 || v.Product != "Икра" || v.Queue != "pending" || v.Attempts != 3 || v.Error != "1С недоступна" || len(v.Items) != 0 {
		t.Fatalf("active return: %+v", v)
	}
	if list, _ = s.StoreReturns(ctx, 60, "UTC"); len(list) != 2 || list[1].ID != old || list[1].Number != "00042" || list[1].Queue != "" {
		t.Fatalf("older ones: %+v", list)
	}
	one, err := s.StoreReturn(ctx, active, "UTC")
	if err != nil || len(one.Items) != 2 || one.Items[0].Code != "ЦБ-1" || one.Items[0].Amount != 2 || len(one.Items[0].Marks) != 2 ||
		one.Items[1].Name != "Форель" || len(one.Items[1].Marks) != 0 {
		t.Fatalf("one: %+v %v", one, err)
	}
	if _, err = s.StoreReturn(ctx, "00000000-0000-0000-0000-0000000000ff", "UTC"); err == nil {
		t.Fatal("an unknown return found")
	}
}
